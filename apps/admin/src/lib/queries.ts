import "server-only";

import type { OrderStatus } from "./format";
import { adminGql } from "./gateway";

export type Address = {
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
export type OrderLine = { sku: string; name: string; size: number; unitPriceCents: number; quantity: number; totalCents: number };
export type Order = {
	id: string;
	accountId: string;
	status: OrderStatus;
	email: string;
	totalCents: number;
	subtotalCents: number;
	shippingCents: number;
	currency: string;
	createdAt: string;
	updatedAt: string;
	shippingAddress: Address | null;
	shippingMethod: { name: string; minDays: number; maxDays: number } | null;
	lines: OrderLine[];
};
export type Variant = { sku: string; size: number; stock: number };
export type Product = {
	id: string;
	slug: string;
	name: string;
	description: string;
	color: string;
	category: string;
	priceCents: number;
	currency: string;
	inStock: boolean;
	createdAt: string;
	images: { url: string; alt: string }[];
	variants: Variant[];
};

const ADDRESS = "firstName lastName company street1 street2 city postalCode countryArea country phone";
export const ORDER_FIELDS = `id accountId status email totalCents subtotalCents shippingCents currency createdAt updatedAt
	shippingAddress { ${ADDRESS} } shippingMethod { name minDays maxDays }
	lines { sku name size unitPriceCents quantity totalCents }`;
export const PRODUCT_FIELDS = `id slug name description color category priceCents currency inStock createdAt
	images { url alt } variants { sku size stock }`;

export async function orderStats() {
	return (
		await adminGql<{
			orderStats: {
				byStatus: { status: OrderStatus; orders: number; totalCents: number }[];
				revenueCents: number;
				currency: string;
			};
		}>(`{ orderStats { byStatus { status orders totalCents } revenueCents currency } }`)
	).orderStats;
}

export async function listOrders(status: OrderStatus | undefined, skip: number, take: number) {
	return (
		await adminGql<{ adminOrders: { total: number; items: Order[] } }>(
			`query($s: OrderStatus, $p: PaginationInput) { adminOrders(status: $s, pagination: $p) { total items { ${ORDER_FIELDS} } } }`,
			{ s: status ?? null, p: { skip, take } },
		)
	).adminOrders;
}

export async function getOrder(id: string) {
	return (await adminGql<{ order: Order | null }>(`query($id: String!) { order(id: $id) { ${ORDER_FIELDS} } }`, { id })).order;
}

export async function listProducts() {
	return (await adminGql<{ products: Product[] }>(`{ products(pagination: { take: 100 }) { ${PRODUCT_FIELDS} } }`)).products;
}

export async function getProduct(id: string) {
	return (await adminGql<{ product: Product | null }>(`query($id: String) { product(id: $id) { ${PRODUCT_FIELDS} } }`, { id }))
		.product;
}

export async function listCategories() {
	return (await adminGql<{ categories: { slug: string; name: string }[] }>(`{ categories { slug name } }`)).categories;
}
