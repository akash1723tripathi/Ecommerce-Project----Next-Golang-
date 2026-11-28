import "server-only";

import { goGraphQL } from "./gateway";

/** Catalog shapes as the Go gateway returns them. */
export type GoVariant = { sku: string; size: number; stock: number; inStock: boolean };
export type GoImage = { url: string; alt: string };
export type GoProduct = {
	id: string;
	slug: string;
	name: string;
	description: string;
	color: string;
	category: string;
	price: number;
	priceCents: number;
	currency: string;
	inStock: boolean;
	variants: GoVariant[];
	images: GoImage[];
	createdAt: string;
};
export type GoCategory = { slug: string; name: string };

const PRODUCT_FIELDS = `
	id slug name description color category price priceCents currency inStock createdAt
	variants { sku size stock inStock }
	images { url alt }
`;

/** The Go gateway caps one page at 100 products. */
export const GO_MAX_TAKE = 100;

export async function listProducts(filter: {
	category?: string;
	query?: string;
	ids?: string[];
	skip?: number;
	take?: number;
}): Promise<GoProduct[]> {
	const data = await goGraphQL<{ products: GoProduct[] }>(
		`query($f: ProductFilter, $p: PaginationInput) { products(filter: $f, pagination: $p) { ${PRODUCT_FIELDS} } }`,
		{
			f: {
				...(filter.category ? { category: filter.category } : {}),
				...(filter.query ? { query: filter.query } : {}),
				...(filter.ids?.length ? { ids: filter.ids } : {}),
			},
			p: { skip: filter.skip ?? 0, take: filter.take ?? GO_MAX_TAKE },
		},
	);
	return data.products;
}

export async function productBySlug(slug: string): Promise<GoProduct | null> {
	const data = await goGraphQL<{ product: GoProduct | null }>(
		`query($slug: String) { product(slug: $slug) { ${PRODUCT_FIELDS} } }`,
		{ slug },
	);
	return data.product;
}

export async function productById(id: string): Promise<GoProduct | null> {
	const data = await goGraphQL<{ product: GoProduct | null }>(
		`query($id: String) { product(id: $id) { ${PRODUCT_FIELDS} } }`,
		{ id },
	);
	return data.product;
}

export async function listCategories(): Promise<GoCategory[]> {
	const data = await goGraphQL<{ categories: GoCategory[] }>(`{ categories { slug name } }`);
	return data.categories;
}

/** SKUs look like `PACE-RUNNER-9.5`: the product slug, upper-cased, plus the size. */
export function slugFromSku(sku: string): string | null {
	const match = /^(.*)-\d+(?:\.\d)?$/.exec(sku);
	return match?.[1] ? match[1].toLowerCase() : null;
}
