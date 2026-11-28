import "server-only";

import type { GoProduct } from "./catalog";
import { goGraphQL } from "./gateway";

/** Cart shapes as the Go gateway returns them (prices from the live catalog). */
export type GoCartLine = {
	sku: string;
	quantity: number;
	size: number;
	unitPriceCents: number;
	totalCents: number;
	stock: number;
	available: boolean;
	product: Pick<GoProduct, "id" | "slug" | "name" | "category" | "images" | "price" | "currency">;
};
export type GoAddress = {
	firstName: string;
	lastName: string;
	company: string;
	street1: string;
	street2: string;
	city: string;
	postalCode: string;
	countryArea: string;
	country: string;
	phone: string;
};
export type GoShippingMethod = { id: string; name: string; priceCents: number; minDays: number; maxDays: number };
export type GoCart = {
	id: string;
	lines: GoCartLine[];
	totalQuantity: number;
	subtotal: number;
	subtotalCents: number;
	currency: string;
	checkoutReady: boolean;
	email: string | null;
	shippingAddress: GoAddress | null;
	billingAddress: GoAddress | null;
	deliveryMethod: GoShippingMethod | null;
	shippingOptions: GoShippingMethod[];
	shippingCents: number;
	totalCents: number;
	orderId: string | null;
};

const ADDRESS_FIELDS = "firstName lastName company street1 street2 city postalCode countryArea country phone";
const METHOD_FIELDS = "id name priceCents minDays maxDays";

const CART_FIELDS = `
	id totalQuantity subtotal subtotalCents currency checkoutReady
	email shippingCents totalCents orderId
	shippingAddress { ${ADDRESS_FIELDS} } billingAddress { ${ADDRESS_FIELDS} }
	deliveryMethod { ${METHOD_FIELDS} } shippingOptions { ${METHOD_FIELDS} }
	lines {
		sku quantity size unitPriceCents totalCents stock available
		product { id slug name category price currency images { url alt } }
	}
`;

export async function createCart(): Promise<GoCart> {
	return (await goGraphQL<{ cartCreate: GoCart }>(`mutation { cartCreate { ${CART_FIELDS} } }`)).cartCreate;
}

/** Null when the cart does not exist or has expired. */
export async function getCart(id: string): Promise<GoCart | null> {
	return (await goGraphQL<{ cart: GoCart | null }>(`query($id: String!) { cart(id: $id) { ${CART_FIELDS} } }`, { id })).cart;
}

export async function addToCart(cartId: string, sku: string, quantity: number): Promise<GoCart> {
	const data = await goGraphQL<{ cartAddItem: GoCart }>(
		`mutation($c: String!, $s: String!, $q: Int!) { cartAddItem(cartId: $c, sku: $s, quantity: $q) { ${CART_FIELDS} } }`,
		{ c: cartId, s: sku, q: quantity },
	);
	return data.cartAddItem;
}

/** Quantity 0 removes the size. */
export async function setCartQuantity(cartId: string, sku: string, quantity: number): Promise<GoCart> {
	const data = await goGraphQL<{ cartUpdateItem: GoCart }>(
		`mutation($c: String!, $s: String!, $q: Int!) { cartUpdateItem(cartId: $c, sku: $s, quantity: $q) { ${CART_FIELDS} } }`,
		{ c: cartId, s: sku, q: quantity },
	);
	return data.cartUpdateItem;
}

export type GoAddressInput = Omit<GoAddress, "company" | "street2" | "countryArea" | "phone"> &
	Partial<Pick<GoAddress, "company" | "street2" | "countryArea" | "phone">>;

export async function setCartEmail(cartId: string, email: string): Promise<GoCart> {
	const data = await goGraphQL<{ cartSetEmail: GoCart }>(
		`mutation($c: String!, $e: String!) { cartSetEmail(cartId: $c, email: $e) { ${CART_FIELDS} } }`,
		{ c: cartId, e: email },
	);
	return data.cartSetEmail;
}

export async function setCartShippingAddress(cartId: string, address: GoAddressInput): Promise<GoCart> {
	const data = await goGraphQL<{ cartSetShippingAddress: GoCart }>(
		`mutation($c: String!, $a: AddressInput!) { cartSetShippingAddress(cartId: $c, address: $a) { ${CART_FIELDS} } }`,
		{ c: cartId, a: address },
	);
	return data.cartSetShippingAddress;
}

export async function setCartBillingAddress(cartId: string, address: GoAddressInput): Promise<GoCart> {
	const data = await goGraphQL<{ cartSetBillingAddress: GoCart }>(
		`mutation($c: String!, $a: AddressInput!) { cartSetBillingAddress(cartId: $c, address: $a) { ${CART_FIELDS} } }`,
		{ c: cartId, a: address },
	);
	return data.cartSetBillingAddress;
}

export async function setCartDeliveryMethod(cartId: string, methodId: string): Promise<GoCart> {
	const data = await goGraphQL<{ cartSetDeliveryMethod: GoCart }>(
		`mutation($c: String!, $m: String!) { cartSetDeliveryMethod(cartId: $c, methodId: $m) { ${CART_FIELDS} } }`,
		{ c: cartId, m: methodId },
	);
	return data.cartSetDeliveryMethod;
}

export async function deleteCart(cartId: string): Promise<void> {
	await goGraphQL(`mutation($c: String!) { cartDelete(cartId: $c) }`, { c: cartId });
}
