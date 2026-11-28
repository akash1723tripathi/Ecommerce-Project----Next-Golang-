import "server-only";

import { currentAccessToken } from "../auth";
import {
	addToCart,
	createCart,
	deleteCart,
	getCart,
	setCartBillingAddress,
	setCartDeliveryMethod,
	setCartEmail,
	setCartQuantity,
	setCartShippingAddress,
	type GoAddress,
	type GoAddressInput,
	type GoCart,
	type GoShippingMethod,
} from "../cart";
import { listProducts } from "../catalog";
import { sizeLabel } from "../catalog-mappers";
import { goGraphQL, GoGatewayError } from "../gateway";

/**
 * Saleor checkout app (src/checkout) -> Go.
 *
 * The checkout ID is the Go cart ID. Email, addresses and the delivery method
 * live on the Go cart. Paying maps Saleor's Stripe-app protocol onto Go:
 *   transactionInitialize -> Go checkout (places the order, holds stock;
 *                            idempotent per cart) + payOrder (PaymentIntent)
 *   Stripe.js confirms the card in the browser
 *   transactionProcess    -> reports the order's payment status
 *   checkoutComplete      -> returns the order and deletes the cart
 * The order turns PAID only when Stripe's signed webhook reaches Go.
 */

const STRIPE_GATEWAY_ID = "saleor.app.payment.stripe";
const CHANNEL = () => process.env.NEXT_PUBLIC_DEFAULT_CHANNEL || "default";
const SHIPPING_COUNTRIES = ["US", "CA", "GB", "IE", "DE", "FR", "NL", "ES", "IT", "IN", "AU", "NZ", "JP", "SG"];

const money = (cents: number, currency = "USD") => ({ amount: cents / 100, currency });
const gross = (cents: number, currency = "USD") => ({ gross: money(cents, currency) });

const regionNames = new Intl.DisplayNames(["en"], { type: "region" });
const countryName = (code: string) => {
	try {
		return regionNames.of(code) ?? code;
	} catch {
		return code;
	}
};

// ---------------------------------------------------------------------------
// Shapes
// ---------------------------------------------------------------------------

type SaleorAddressInput = {
	firstName?: string | null;
	lastName?: string | null;
	companyName?: string | null;
	streetAddress1?: string | null;
	streetAddress2?: string | null;
	city?: string | null;
	cityArea?: string | null;
	postalCode?: string | null;
	country?: string | null;
	countryArea?: string | null;
	phone?: string | null;
};

function toGoAddress(a: SaleorAddressInput): GoAddressInput {
	return {
		firstName: a.firstName ?? "",
		lastName: a.lastName ?? "",
		company: a.companyName ?? "",
		street1: a.streetAddress1 ?? "",
		street2: a.streetAddress2 ?? "",
		city: a.city ?? "",
		postalCode: a.postalCode ?? "",
		countryArea: a.countryArea ?? "",
		country: a.country ?? "",
		phone: a.phone ?? "",
	};
}

export function saleorAddress(a: GoAddress | null | undefined, id: string) {
	if (!a) return null;
	return {
		id,
		firstName: a.firstName,
		lastName: a.lastName,
		companyName: a.company,
		streetAddress1: a.street1,
		streetAddress2: a.street2,
		city: a.city,
		cityArea: "",
		postalCode: a.postalCode,
		countryArea: a.countryArea,
		phone: a.phone || null,
		country: { code: a.country, country: countryName(a.country) },
	};
}

function deliveryMethodNode(m: GoShippingMethod, currency: string) {
	return {
		id: m.id,
		name: `${m.name} (${m.minDays}-${m.maxDays} business days)`,
		active: true,
		price: money(m.priceCents, currency),
		minimumDeliveryDays: m.minDays,
		maximumDeliveryDays: m.maxDays,
	};
}

type GoOrderStatus = "PENDING" | "PAID" | "SHIPPED" | "DELIVERED" | "CANCELLED";

async function orderStatus(orderId: string | null): Promise<GoOrderStatus | null> {
	const token = await currentAccessToken();
	if (!orderId || !token) return null;
	const data = await goGraphQL<{ order: { status: GoOrderStatus } | null }>(
		`query($id: String!) { order(id: $id) { status } }`,
		{ id: orderId },
		token,
	).catch(() => ({ order: null }));
	return data.order?.status ?? null;
}

async function signedInUser(): Promise<{ id: string; email: string } | null> {
	const token = await currentAccessToken();
	if (!token) return null;
	const data = await goGraphQL<{ me: { id: string; email: string } | null }>(`{ me { id email } }`, {}, token).catch(
		() => ({ me: null }),
	);
	return data.me ?? null;
}

/** Saleor CheckoutFragment from a Go cart. */
async function checkoutFragment(cart: GoCart) {
	const [status, user] = await Promise.all([orderStatus(cart.orderId), signedInUser()]);
	// Like Saleor: a signed-in shopper's checkout uses their account email.
	if (!cart.email && user && cart.lines.length > 0) {
		cart = await setCartEmail(cart.id, user.email).catch(() => ({ ...cart, email: user.email }));
	}
	const userId = user?.id ?? null;
	const paid = status === "PAID" || status === "SHIPPED" || status === "DELIVERED";
	const currency = cart.currency;
	return {
		id: cart.id,
		email: cart.email,
		discount: money(0, currency),
		voucherCode: null,
		discountName: null,
		translatedDiscountName: null,
		giftCards: [],
		channel: { id: CHANNEL(), slug: CHANNEL() },
		user: userId ? { id: userId } : null,
		shippingAddress: saleorAddress(cart.shippingAddress, `${cart.id}:shipping`),
		billingAddress: saleorAddress(cart.billingAddress, `${cart.id}:billing`),
		authorizeStatus: paid ? "FULL" : "NONE",
		chargeStatus: paid ? "FULL" : "NONE",
		isShippingRequired: true,
		availablePaymentGateways: [{ id: STRIPE_GATEWAY_ID, name: "Stripe", currencies: [currency], config: [] }],
		delivery: cart.deliveryMethod
			? { id: cart.deliveryMethod.id, shippingMethod: { id: cart.deliveryMethod.id, name: cart.deliveryMethod.name } }
			: null,
		problems: cart.lines
			.filter((l) => !l.available)
			.map((l) => ({
				__typename: "CheckoutLineProblemInsufficientStock",
				availableQuantity: l.stock,
				line: { id: l.sku },
			})),
		totalPrice: { gross: money(cart.totalCents, currency), tax: money(0, currency) },
		shippingPrice: gross(cart.shippingCents, currency),
		subtotalPrice: gross(cart.subtotalCents, currency),
		lines: cart.lines.map((l) => {
			const size = sizeLabel(l.size);
			const image = l.product.images[0];
			return {
				id: l.sku,
				quantity: l.quantity,
				isGift: false,
				totalPrice: gross(l.totalCents, currency),
				unitPrice: gross(l.unitPriceCents, currency),
				undiscountedUnitPrice: money(l.unitPriceCents, currency),
				variant: {
					id: l.sku,
					name: `US ${size}`,
					sku: l.sku,
					translation: null,
					attributes: [{ values: [{ name: `US ${size}`, dateTime: null, boolean: null, translation: null }] }],
					product: {
						name: l.product.name,
						translation: null,
						media: image ? [{ alt: image.alt, type: "IMAGE", url: image.url }] : [],
					},
					media: [],
				},
			};
		}),
	};
}

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

function checkoutErrors(error: unknown, field: string | null = null) {
	if (!(error instanceof GoGatewayError) || !error.code || error.code === "HTTP" || error.code === "CONFIG") {
		throw error;
	}
	const code =
		error.code === "BAD_USER_INPUT"
			? "INVALID"
			: error.code === "FAILED_PRECONDITION"
				? "INSUFFICIENT_STOCK"
				: error.code === "UNAUTHENTICATED"
					? "UNAUTHENTICATED"
					: error.code;
	return [{ message: error.message, field, code }];
}

/** Runs a cart change and returns Saleor's `{ checkout, errors }` payload. */
async function checkoutPayload(run: () => Promise<GoCart>, field: string | null) {
	try {
		return { checkout: await checkoutFragment(await run()), errors: [] };
	} catch (error) {
		return { checkout: null, errors: checkoutErrors(error, field) };
	}
}

async function cartOrThrow(id: string): Promise<GoCart> {
	const cart = await getCart(id);
	if (!cart) throw new GoGatewayError("This checkout has expired. Please return to your bag.", "NOT_FOUND");
	return cart;
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

async function checkout(vars: { id: string }) {
	const cart = await getCart(vars.id);
	return { checkout: cart ? await checkoutFragment(cart) : null };
}

async function checkoutCreate() {
	return { checkoutCreate: await checkoutPayload(() => createCart(), null) };
}

async function checkoutLinesAdd(vars: { checkoutId: string; lines: { variantId: string; quantity: number }[] }) {
	return {
		checkoutLinesAdd: await checkoutPayload(async () => {
			let cart = await cartOrThrow(vars.checkoutId);
			for (const l of vars.lines) cart = await addToCart(vars.checkoutId, l.variantId, l.quantity);
			return cart;
		}, "lines"),
	};
}

type LineUpdate = { lineId?: string | null; variantId?: string | null; quantity?: number | null };

async function checkoutLinesUpdate(vars: { checkoutId: string; lines: LineUpdate[] }) {
	return {
		checkoutLinesUpdate: await checkoutPayload(async () => {
			let cart = await cartOrThrow(vars.checkoutId);
			for (const l of vars.lines) {
				const sku = l.lineId ?? l.variantId;
				if (sku) cart = await setCartQuantity(vars.checkoutId, sku, Math.max(0, l.quantity ?? 0));
			}
			return cart;
		}, "quantity"),
	};
}

async function checkoutLinesDelete(vars: { checkoutId: string; lineIds: string[] }) {
	return {
		checkoutLinesDelete: await checkoutPayload(async () => {
			let cart = await cartOrThrow(vars.checkoutId);
			for (const sku of vars.lineIds) cart = await setCartQuantity(vars.checkoutId, sku, 0);
			return cart;
		}, "lineIds"),
	};
}

async function checkoutEmailUpdate(vars: { checkoutId: string; email: string }) {
	return { checkoutEmailUpdate: await checkoutPayload(() => setCartEmail(vars.checkoutId, vars.email), "email") };
}

async function checkoutShippingAddressUpdate(vars: { checkoutId: string; shippingAddress: SaleorAddressInput }) {
	return {
		checkoutShippingAddressUpdate: await checkoutPayload(
			() => setCartShippingAddress(vars.checkoutId, toGoAddress(vars.shippingAddress)),
			"shippingAddress",
		),
	};
}

async function checkoutBillingAddressUpdate(vars: { checkoutId: string; billingAddress: SaleorAddressInput }) {
	return {
		checkoutBillingAddressUpdate: await checkoutPayload(
			() => setCartBillingAddress(vars.checkoutId, toGoAddress(vars.billingAddress)),
			"billingAddress",
		),
	};
}

async function checkoutDeliveryMethodUpdate(vars: { checkoutId: string; deliveryMethodId: string }) {
	return {
		checkoutDeliveryMethodUpdate: await checkoutPayload(
			() => setCartDeliveryMethod(vars.checkoutId, vars.deliveryMethodId),
			"deliveryMethodId",
		),
	};
}

async function deliveryOptionsCalculate(vars: { id: string }) {
	const cart = await getCart(vars.id);
	if (!cart) {
		return { deliveryOptionsCalculate: { deliveries: [], errors: [{ field: "id", message: "Checkout not found", code: "NOT_FOUND" }] } };
	}
	return {
		deliveryOptionsCalculate: {
			deliveries: cart.shippingOptions.map((m) => ({ id: m.id, shippingMethod: deliveryMethodNode(m, cart.currency) })),
			errors: [],
		},
	};
}

/** Go carts are not owned by an account; the order is, when it is placed. */
async function checkoutCustomerAttach(vars: { checkoutId: string }) {
	return { checkoutCustomerAttach: await checkoutPayload(() => cartOrThrow(vars.checkoutId), null) };
}

async function checkoutCustomerDetach(vars: { checkoutId: string }) {
	return { checkoutCustomerDetach: await checkoutPayload(() => cartOrThrow(vars.checkoutId), null) };
}

async function checkoutAddPromoCode(vars: { checkoutId: string }) {
	const cart = await getCart(vars.checkoutId);
	return {
		checkoutAddPromoCode: {
			checkout: cart ? await checkoutFragment(cart) : null,
			errors: [{ field: "promoCode", message: "Promo codes aren't available yet.", code: "INVALID" }],
		},
	};
}

async function checkoutRemovePromoCode(vars: { checkoutId: string }) {
	return { checkoutRemovePromoCode: await checkoutPayload(() => cartOrThrow(vars.checkoutId), "promoCode") };
}

/** Saleor copies checkout metadata onto orders; Go orders have no metadata yet. */
async function checkoutCommerceContext(vars: { id: string }) {
	return { checkout: { id: vars.id, metadata: [] } };
}

async function checkoutMetadataUpdate(vars: { id: string }) {
	return { updateMetadata: { errors: [], item: { id: vars.id } } };
}

async function channel() {
	return { channel: { countries: SHIPPING_COUNTRIES.map((code) => ({ code })) } };
}

/** One generic address format; the Go service validates the essentials. */
async function addressValidationRules(vars: { countryCode: string }) {
	const usLike = ["US", "CA", "AU", "IN"].includes(vars.countryCode);
	return {
		addressValidationRules: {
			addressFormat: "",
			allowedFields: ["name", "companyName", "streetAddress1", "streetAddress2", "city", "postalCode", "countryArea", "phone"],
			requiredFields: ["streetAddress1", "city", "postalCode", ...(usLike ? ["countryArea"] : [])],
			countryAreaType: vars.countryCode === "CA" ? "province" : "state",
			postalCodeType: vars.countryCode === "US" ? "zip" : "postal",
			cityType: "city",
			countryAreaChoices: [],
		},
	};
}

async function paymentGatewaysInitialize() {
	const { paymentConfig } = await goGraphQL<{ paymentConfig: { publishableKey: string } }>(
		`{ paymentConfig { publishableKey } }`,
	);
	return {
		paymentGatewayInitialize: {
			errors: [],
			gatewayConfigs: [{ id: STRIPE_GATEWAY_ID, data: { stripePublishableKey: paymentConfig.publishableKey }, errors: [] }],
		},
	};
}

function transactionFailure(message: string) {
	return {
		transaction: null,
		transactionEvent: { type: "CHARGE_FAILURE", message },
		data: null,
		errors: [{ field: null, code: "INVALID", message }],
	};
}

/** Places (or resumes) the order for this cart and starts the Stripe payment. */
async function transactionInitialize(vars: { checkoutId: string }) {
	const token = await currentAccessToken();
	if (!token) {
		return {
			transactionInitialize: transactionFailure("Please sign in to pay. Guest checkout isn't available yet."),
		};
	}
	try {
		const { checkout: order } = await goGraphQL<{ checkout: { id: string } }>(
			`mutation($c: String!) { checkout(cartId: $c) { id } }`,
			{ c: vars.checkoutId },
			token,
		);
		const { payOrder } = await goGraphQL<{ payOrder: { clientSecret: string } }>(
			`mutation($o: String!) { payOrder(orderId: $o) { clientSecret } }`,
			{ o: order.id },
			token,
		);
		return {
			transactionInitialize: {
				transaction: { id: order.id, actions: [] },
				transactionEvent: { type: "CHARGE_ACTION_REQUIRED", message: "" },
				data: { paymentIntent: { stripeClientSecret: payOrder.clientSecret } },
				errors: [],
			},
		};
	} catch (error) {
		if (!(error instanceof GoGatewayError) || error.code === "HTTP" || error.code === "CONFIG") throw error;
		return { transactionInitialize: transactionFailure(error.message) };
	}
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

/** Waits briefly for Stripe's webhook to mark the order paid. */
async function waitForPayment(orderId: string, attempts = 12): Promise<GoOrderStatus | null> {
	let status = await orderStatus(orderId);
	for (let i = 0; i < attempts && status === "PENDING"; i++) {
		await sleep(500);
		status = await orderStatus(orderId);
	}
	return status;
}

/**
 * Called after Stripe.js confirmed the card. The webhook usually lands within
 * a second; if it has not yet, the payment is still in flight (not failed).
 */
async function transactionProcess(vars: { id: string }) {
	const status = await waitForPayment(vars.id, 6);
	const event =
		status === "CANCELLED"
			? { type: "CHARGE_FAILURE", message: "This order was cancelled before the payment arrived; it will be refunded." }
			: status === "PENDING" || status === null
				? { type: "CHARGE_REQUEST", message: "" }
				: { type: "CHARGE_SUCCESS", message: "" };
	return {
		transactionProcess: { transaction: { id: vars.id, actions: [] }, transactionEvent: event, data: null, errors: [] },
	};
}

/** Returns the order placed from this cart and clears the bag. */
async function checkoutComplete(vars: { checkoutId: string }) {
	const cart = await getCart(vars.checkoutId);
	const orderId = cart?.orderId;
	if (!orderId) {
		return {
			checkoutComplete: {
				order: null,
				errors: [{ field: null, code: "CHECKOUT_NOT_FULLY_PAID", message: "No payment found for this checkout." }],
			},
		};
	}
	const status = await waitForPayment(orderId);
	if (status === "CANCELLED" || status === null) {
		return {
			checkoutComplete: {
				order: null,
				errors: [{ field: null, code: "INVALID", message: "This order could not be completed." }],
			},
		};
	}
	// Stripe has confirmed the card in the browser; a still-PENDING order only
	// means the webhook is a moment behind. The bag is done either way.
	await deleteCart(vars.checkoutId).catch(() => undefined);
	return {
		checkoutComplete: {
			order: { id: orderId, channel: { slug: CHANNEL() }, total: { gross: money(cart.totalCents, cart.currency) } },
			errors: [],
		},
	};
}

// ---------------------------------------------------------------------------
// Order confirmation and the signed-in user (checkout app queries)
// ---------------------------------------------------------------------------

type GoFullOrder = {
	id: string;
	status: GoOrderStatus;
	email: string;
	totalCents: number;
	subtotalCents: number;
	shippingCents: number;
	currency: string;
	createdAt: string;
	shippingAddress: GoAddress | null;
	shippingMethod: GoShippingMethod | null;
	lines: { sku: string; productId: string; name: string; size: number; unitPriceCents: number; quantity: number; totalCents: number }[];
};

const ORDER_LABELS: Record<GoOrderStatus, { status: string; label: string }> = {
	PENDING: { status: "UNCONFIRMED", label: "Awaiting payment" },
	PAID: { status: "UNFULFILLED", label: "Paid" },
	SHIPPED: { status: "PARTIALLY_FULFILLED", label: "Shipped" },
	DELIVERED: { status: "FULFILLED", label: "Delivered" },
	CANCELLED: { status: "CANCELED", label: "Cancelled" },
};

/** Saleor OrderFragment for the confirmation page. Owner or admin only (Go checks). */
async function order(vars: { id: string }) {
	const token = await currentAccessToken();
	if (!token) return { order: null };
	const ADDRESS = "firstName lastName company street1 street2 city postalCode countryArea country phone";
	const data = await goGraphQL<{ order: GoFullOrder | null }>(
		`query($id: String!) { order(id: $id) {
			id status email totalCents subtotalCents shippingCents currency createdAt
			shippingAddress { ${ADDRESS} } shippingMethod { id name priceCents minDays maxDays }
			lines { sku productId name size unitPriceCents quantity totalCents }
		} }`,
		{ id: vars.id },
		token,
	).catch((error: unknown) => {
		if (error instanceof GoGatewayError && error.code !== "HTTP" && error.code !== "CONFIG") return { order: null };
		throw error;
	});
	const o = data.order;
	if (!o) return { order: null };

	const products = await listProducts({ ids: [...new Set(o.lines.map((l) => l.productId))] });
	const imageOf = new Map(products.map((p) => [p.id, p.images[0]]));
	const paid = o.status === "PAID" || o.status === "SHIPPED" || o.status === "DELIVERED";
	const c = o.currency;
	return {
		order: {
			id: o.id,
			number: o.id,
			created: o.createdAt,
			status: ORDER_LABELS[o.status].status,
			statusDisplay: ORDER_LABELS[o.status].label,
			userEmail: o.email,
			isPaid: paid,
			channel: { slug: CHANNEL() },
			discounts: [],
			chargeStatus: paid ? "FULL" : "NONE",
			authorizeStatus: paid ? "FULL" : "NONE",
			shippingAddress: saleorAddress(o.shippingAddress, `${o.id}:shipping`),
			billingAddress: null,
			deliveryMethod: o.shippingMethod
				? {
						__typename: "ShippingMethod",
						name: `${o.shippingMethod.name} (${o.shippingMethod.minDays}-${o.shippingMethod.maxDays} business days)`,
						minimumDeliveryDays: o.shippingMethod.minDays,
						maximumDeliveryDays: o.shippingMethod.maxDays,
					}
				: null,
			total: { gross: money(o.totalCents, c), tax: money(0, c) },
			shippingPrice: gross(o.shippingCents, c),
			subtotal: gross(o.subtotalCents, c),
			totalCaptured: money(paid ? o.totalCents : 0, c),
			totalBalance: money(paid ? 0 : -o.totalCents, c),
			fulfillments: [],
			lines: o.lines.map((l) => {
				const size = `US ${sizeLabel(l.size)}`;
				const image = imageOf.get(l.productId);
				return {
					id: `${o.id}:${l.sku}`,
					quantity: l.quantity,
					productName: l.name,
					variantName: size,
					thumbnail: image ? { url: image.url, alt: image.alt } : null,
					totalPrice: gross(l.totalCents, c),
					unitPrice: gross(l.unitPriceCents, c),
					undiscountedUnitPrice: gross(l.unitPriceCents, c),
					variant: {
						name: size,
						translation: null,
						product: { name: l.name, translation: null },
						attributes: [{ values: [{ name: size, dateTime: null, boolean: null, translation: null }] }],
					},
				};
			}),
		},
	};
}

/** Saleor order numbers are integers; Go order IDs are not, so lookups go by ID. */
async function ordersByNumber() {
	return { orders: { edges: [] } };
}

async function user() {
	const token = await currentAccessToken();
	if (!token) return { user: null };
	const data = await goGraphQL<{ me: { id: string; email: string } | null }>(`{ me { id email } }`, {}, token).catch(
		() => ({ me: null }),
	);
	if (!data.me) return { user: null };
	return {
		user: { id: data.me.id, email: data.me.email, addresses: [], defaultBillingAddress: null, defaultShippingAddress: null },
	};
}

async function userSetDefaultAddress() {
	return { accountSetDefaultAddress: { errors: [], user: null } };
}

export const checkoutOperations = {
	checkout,
	checkoutCreate,
	checkoutLinesAdd,
	checkoutLinesUpdate,
	checkoutLinesDelete,
	checkoutEmailUpdate,
	checkoutShippingAddressUpdate,
	checkoutBillingAddressUpdate,
	checkoutDeliveryMethodUpdate,
	deliveryOptionsCalculate,
	checkoutCustomerAttach,
	checkoutCustomerDetach,
	checkoutAddPromoCode,
	checkoutRemovePromoCode,
	checkoutCommerceContext,
	checkoutMetadataUpdate,
	channel,
	addressValidationRules,
	paymentGatewaysInitialize,
	transactionInitialize,
	transactionProcess,
	checkoutComplete,
	order,
	ordersByNumber,
	user,
	userSetDefaultAddress,
} satisfies Record<string, (vars: never) => Promise<unknown>>;
