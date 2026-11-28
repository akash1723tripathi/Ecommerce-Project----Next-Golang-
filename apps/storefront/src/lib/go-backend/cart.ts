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
export type GoCart = {
	id: string;
	lines: GoCartLine[];
	totalQuantity: number;
	subtotal: number;
	subtotalCents: number;
	currency: string;
	checkoutReady: boolean;
};

const CART_FIELDS = `
	id totalQuantity subtotal subtotalCents currency checkoutReady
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
