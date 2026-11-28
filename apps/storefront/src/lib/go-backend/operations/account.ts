import "server-only";

import { OrderStatus, PaymentChargeStatusEnum } from "@/gql/graphql";
import { currentAccessToken } from "../auth";
import { listCategories, listProducts, type GoCategory, type GoProduct } from "../catalog";
import { categoryNode, sizeLabel } from "../catalog-mappers";
import { goGraphQL, GoGatewayError } from "../gateway";

/**
 * Signed-in reads (Saleor `me`) -> Go `me`. The access token comes from the
 * session cookie, which the middleware keeps fresh. No token, or a token the
 * gateway rejects, means "signed out" (`me: null`), as with Saleor.
 */

type GoOrderLine = {
	sku: string;
	productId: string;
	name: string;
	size: number;
	unitPriceCents: number;
	quantity: number;
	totalCents: number;
};
type GoOrder = {
	id: string;
	status: "PENDING" | "PAID" | "SHIPPED" | "DELIVERED" | "CANCELLED";
	totalCents: number;
	currency: string;
	createdAt: string;
	lines: GoOrderLine[];
};
type GoMe = { id: string; name: string; email: string; createdAt: string; orders?: GoOrder[] };

const ORDER_FIELDS = "id status totalCents currency createdAt lines { sku productId name size unitPriceCents quantity totalCents }";

async function fetchMe(withOrders: boolean): Promise<GoMe | null> {
	const token = await currentAccessToken();
	if (!token) return null;
	try {
		const data = await goGraphQL<{ me: GoMe | null }>(
			`{ me { id name email createdAt ${withOrders ? `orders { ${ORDER_FIELDS} }` : ""} } }`,
			{},
			token,
		);
		return data.me;
	} catch (error) {
		if (error instanceof GoGatewayError && error.code === "UNAUTHENTICATED") return null;
		throw error;
	}
}

function userDetails(me: GoMe) {
	const [firstName = "", ...rest] = me.name.trim().split(/\s+/);
	return { id: me.id, email: me.email, firstName, lastName: rest.join(" "), avatar: null };
}

const money = (cents: number, currency: string) => ({ gross: { amount: cents / 100, currency } });

/** Go lifecycle -> Saleor's order status, payment status and display label. */
const STATUS: Record<GoOrder["status"], { status: OrderStatus; payment: PaymentChargeStatusEnum; label: string }> = {
	PENDING: { status: OrderStatus.Unconfirmed, payment: PaymentChargeStatusEnum.NotCharged, label: "Awaiting payment" },
	PAID: { status: OrderStatus.Unfulfilled, payment: PaymentChargeStatusEnum.FullyCharged, label: "Paid" },
	SHIPPED: { status: OrderStatus.PartiallyFulfilled, payment: PaymentChargeStatusEnum.FullyCharged, label: "Shipped" },
	DELIVERED: { status: OrderStatus.Fulfilled, payment: PaymentChargeStatusEnum.FullyCharged, label: "Delivered" },
	CANCELLED: { status: OrderStatus.Canceled, payment: PaymentChargeStatusEnum.Cancelled, label: "Cancelled" },
};

function orderNode(o: GoOrder, products: Map<string, GoProduct>, categories: GoCategory[]) {
	const s = STATUS[o.status];
	return {
		id: o.id,
		number: o.id,
		created: o.createdAt,
		status: s.status,
		statusDisplay: s.label,
		paymentStatus: s.payment,
		isPaid: o.status !== "PENDING" && o.status !== "CANCELLED",
		shippingAddress: null,
		billingAddress: null,
		subtotal: money(o.totalCents, o.currency),
		shippingPrice: money(0, o.currency),
		total: { ...money(o.totalCents, o.currency), tax: { amount: 0, currency: o.currency } },
		fulfillments: [],
		lines: o.lines.map((l) => {
			const p = products.get(l.productId);
			const image = p?.images[0];
			return {
				id: `${o.id}:${l.sku}`,
				quantity: l.quantity,
				variant: {
					id: l.sku,
					name: `US ${sizeLabel(l.size)}`,
					translation: null,
					product: {
						id: l.productId,
						name: l.name,
						description: null,
						slug: p?.slug ?? "",
						translation: null,
						thumbnail: image ? { url: image.url, alt: image.alt } : null,
						category: p ? { ...categoryNode(p.category, categories), translation: null } : null,
					},
					pricing: { price: money(l.unitPriceCents, o.currency) },
				},
			};
		}),
	};
}

async function ordersFor(me: GoMe) {
	const orders = me.orders ?? [];
	const ids = [...new Set(orders.flatMap((o) => o.lines.map((l) => l.productId)))];
	const [products, categories] = await Promise.all([
		ids.length ? listProducts({ ids }) : Promise.resolve([]),
		listCategories(),
	]);
	const byId = new Map(products.map((p) => [p.id, p]));
	return orders.map((o) => orderNode(o, byId, categories));
}

async function CurrentUser() {
	const me = await fetchMe(false);
	return { me: me ? userDetails(me) : null };
}

/** Go accounts have no saved addresses yet. */
async function CurrentUserProfile() {
	const me = await fetchMe(false);
	if (!me) return { me: null };
	return {
		me: {
			...userDetails(me),
			dateJoined: me.createdAt,
			addresses: [],
			defaultShippingAddress: null,
			defaultBillingAddress: null,
		},
	};
}

async function CurrentUserOrderList() {
	const me = await fetchMe(true);
	if (!me) return { me: null };
	const orders = await ordersFor(me);
	return { me: { ...userDetails(me), orders: { edges: orders.slice(0, 10).map((node) => ({ node })) } } };
}

async function CurrentUserOrdersPaginated(vars: { first?: number | null; after?: string | null }) {
	const me = await fetchMe(true);
	if (!me) return { me: null };
	const orders = await ordersFor(me);
	const start = vars.after ? orders.findIndex((o) => o.id === vars.after) + 1 : 0;
	const page = orders.slice(start, start + (vars.first ?? 10));
	const end = start + page.length;
	return {
		me: {
			...userDetails(me),
			orders: {
				totalCount: orders.length,
				edges: page.map((node) => ({ node, cursor: node.id })),
				pageInfo: { hasNextPage: end < orders.length, endCursor: page.at(-1)?.id ?? null },
			},
		},
	};
}

async function OrderByNumber() {
	const me = await fetchMe(true);
	if (!me) return { me: null };
	const orders = await ordersFor(me);
	return { me: { orders: { edges: orders.map((node) => ({ node })) } } };
}

export const accountOperations = {
	CurrentUser,
	CurrentUserProfile,
	CurrentUserOrderList,
	CurrentUserOrdersPaginated,
	OrderByNumber,
} satisfies Record<string, (vars: never) => Promise<unknown>>;
