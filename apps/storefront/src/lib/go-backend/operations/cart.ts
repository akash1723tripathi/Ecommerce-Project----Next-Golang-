import "server-only";

import type {
	CheckoutAddLineMutation,
	CheckoutCreateMutation,
	CheckoutDeleteLinesMutation,
	CheckoutFindQuery,
	CheckoutLinesUpdateMutation,
} from "@/gql/graphql";
import { AttributeInputTypeEnum } from "@/gql/graphql";
import { addToCart, createCart, getCart, setCartQuantity, type GoCart, type GoCartLine } from "../cart";
import { listCategories, type GoCategory } from "../catalog";
import { categoryNode, sizeLabel } from "../catalog-mappers";
import { GoGatewayError } from "../gateway";

/**
 * Saleor "checkout" (the cart) -> Go cart service.
 * The Saleor checkout ID is the Go cart ID, and a line ID is the size's SKU.
 */

const money = (cents: number, currency: string) => ({ gross: { amount: cents / 100, currency } });

function lineNode(l: GoCartLine, categories: GoCategory[]) {
	const image = l.product.images[0];
	const size = sizeLabel(l.size);
	const unit = money(l.unitPriceCents, l.product.currency);
	return {
		id: l.sku,
		quantity: l.quantity,
		totalPrice: money(l.totalCents, l.product.currency),
		variant: {
			id: l.sku,
			name: `US ${size}`,
			translation: null,
			product: {
				id: l.product.id,
				name: l.product.name,
				slug: l.product.slug,
				translation: null,
				thumbnail: image ? { url: image.url, alt: image.alt } : null,
				category: { ...categoryNode(l.product.category, categories), translation: null },
			},
			pricing: { price: unit, priceUndiscounted: unit },
			selectionAttributes: [
				{
					attribute: { name: "Size", slug: "size", inputType: AttributeInputTypeEnum.Dropdown, translation: null },
					values: [{ name: size, value: size, translation: null, file: null }],
				},
			],
			nonSelectionAttributes: [],
		},
	};
}

async function checkoutNode(cart: GoCart) {
	const categories = cart.lines.length ? await listCategories() : [];
	return {
		id: cart.id,
		email: null,
		lines: cart.lines.map((l) => lineNode(l, categories)),
		totalPrice: money(cart.subtotalCents, cart.currency),
		channel: { slug: process.env.NEXT_PUBLIC_DEFAULT_CHANNEL || "default" },
	};
}

/** Gateway errors the shopper can act on become Saleor-style payload errors. */
function payloadError(error: unknown, field: string) {
	if (!(error instanceof GoGatewayError) || !error.code || error.code === "HTTP" || error.code === "CONFIG") {
		throw error;
	}
	const code =
		error.code === "FAILED_PRECONDITION"
			? "INSUFFICIENT_STOCK"
			: error.code === "NOT_FOUND"
				? "NOT_FOUND"
				: error.code === "BAD_USER_INPUT"
					? "INVALID"
					: error.code;
	return [{ field, message: error.message, code }];
}

async function CheckoutCreate(): Promise<CheckoutCreateMutation> {
	const cart = await createCart();
	return { checkoutCreate: { checkout: await checkoutNode(cart), errors: [] } } as unknown as CheckoutCreateMutation;
}

async function CheckoutFind(vars: { id: string }): Promise<CheckoutFindQuery> {
	const cart = await getCart(vars.id);
	return { checkout: cart ? await checkoutNode(cart) : null } as unknown as CheckoutFindQuery;
}

async function CheckoutAddLine(vars: { id: string; productVariantId: string }): Promise<CheckoutAddLineMutation> {
	try {
		const cart = await addToCart(vars.id, vars.productVariantId, 1);
		return { checkoutLinesAdd: { checkout: await checkoutNode(cart), errors: [] } } as unknown as CheckoutAddLineMutation;
	} catch (error) {
		return { checkoutLinesAdd: { checkout: null, errors: payloadError(error, "lines") } } as CheckoutAddLineMutation;
	}
}

type LineUpdate = { lineId?: string | null; variantId?: string | null; quantity?: number | null };

async function CheckoutLinesUpdate(vars: { checkoutId: string; lines: LineUpdate[] }): Promise<CheckoutLinesUpdateMutation> {
	try {
		let cart: GoCart | null = null;
		for (const line of vars.lines) {
			const sku = line.lineId ?? line.variantId;
			if (!sku) continue;
			cart = await setCartQuantity(vars.checkoutId, sku, Math.max(0, line.quantity ?? 0));
		}
		cart ??= await getCart(vars.checkoutId);
		if (!cart) throw new GoGatewayError("cart not found or expired", "NOT_FOUND");
		return {
			checkoutLinesUpdate: { checkout: await checkoutNode(cart), errors: [] },
		} as unknown as CheckoutLinesUpdateMutation;
	} catch (error) {
		return {
			checkoutLinesUpdate: { checkout: null, errors: payloadError(error, "quantity") },
		} as unknown as CheckoutLinesUpdateMutation;
	}
}

async function CheckoutDeleteLines(vars: { checkoutId: string; lineIds: string[] }): Promise<CheckoutDeleteLinesMutation> {
	try {
		let cart: GoCart | null = null;
		for (const sku of vars.lineIds) cart = await setCartQuantity(vars.checkoutId, sku, 0);
		cart ??= await getCart(vars.checkoutId);
		if (!cart) throw new GoGatewayError("cart not found or expired", "NOT_FOUND");
		return {
			checkoutLinesDelete: { checkout: await checkoutNode(cart), errors: [] },
		} as unknown as CheckoutDeleteLinesMutation;
	} catch (error) {
		return {
			checkoutLinesDelete: { checkout: null, errors: payloadError(error, "linesIds") },
		} as unknown as CheckoutDeleteLinesMutation;
	}
}

/** Go carts are not tied to an account, so there is nothing to detach. */
async function CheckoutCustomerDetach() {
	return { checkoutCustomerDetach: { errors: [] } };
}

export const cartOperations = {
	CheckoutCreate,
	CheckoutFind,
	CheckoutAddLine,
	CheckoutLinesUpdate,
	CheckoutDeleteLines,
	CheckoutCustomerDetach,
} satisfies Record<string, (vars: never) => Promise<unknown>>;
