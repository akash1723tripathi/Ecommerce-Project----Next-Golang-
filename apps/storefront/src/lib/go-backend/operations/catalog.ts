import "server-only";

import type {
	CategoriesBySlugQuery,
	ChannelsListQuery,
	MenuGetBySlugQuery,
	ProductDetailsQuery,
	ProductListByCategoryQuery,
	ProductListPaginatedQuery,
	ProductListQuery,
	ProductVariantForPdpQuery,
	ProductVariantsForPdpQuery,
} from "@/gql/graphql";
import { listCategories, listProducts, productBySlug, slugFromSku, type GoCategory, type GoProduct } from "../catalog";
import { categoryNode, sizeLabel, slugify, toListItem, toProductDetails, toVariant } from "../catalog-mappers";

// ---------------------------------------------------------------------------
// Listing: filters, sorting and cursor pagination
// ---------------------------------------------------------------------------

// Local, structural views of Saleor's listing inputs: only the fields the
// storefront actually sends (see listing/providers/saleor/constraints.ts).
type PriceRange = { gte?: number | null; lte?: number | null };
type ProductFilterInput = { categories?: string[] | null; price?: PriceRange | null };
type ProductWhereInput = {
	AND?: ProductWhereInput[] | null;
	OR?: ProductWhereInput[] | null;
	category?: { oneOf?: string[] | null; eq?: string | null } | null;
	price?: { range?: PriceRange | null } | null;
	attributes?: { slug?: string | null; values?: (string | null)[] | null }[] | null;
};
type ProductOrder = { field?: string | null; direction?: string | null };

type ListingVars = {
	first?: number | null;
	after?: string | null;
	last?: number | null;
	before?: string | null;
	sortBy?: ProductOrder | null;
	filter?: ProductFilterInput | null;
	where?: ProductWhereInput | null;
	search?: string | null;
};

type Criteria = {
	categories: Set<string>;
	minPrice?: number;
	maxPrice?: number;
	/** attribute slug -> accepted value slugs (OR within, AND across). */
	attributes: Map<string, Set<string>>;
};

/** Reads Saleor's `filter` and nested `where` (AND / OR / category / price / attributes). */
function collectCriteria(vars: ListingVars): Criteria {
	const c: Criteria = { categories: new Set(), attributes: new Map() };
	for (const id of vars.filter?.categories ?? []) c.categories.add(id);
	if (vars.filter?.price) {
		c.minPrice = vars.filter.price.gte ?? undefined;
		c.maxPrice = vars.filter.price.lte ?? undefined;
	}
	const visit = (w: ProductWhereInput | null | undefined) => {
		if (!w) return;
		for (const id of w.category?.oneOf ?? []) c.categories.add(id);
		if (w.category?.eq) c.categories.add(w.category.eq);
		if (w.price?.range) {
			c.minPrice = w.price.range.gte ?? c.minPrice;
			c.maxPrice = w.price.range.lte ?? c.maxPrice;
		}
		for (const a of w.attributes ?? []) {
			// The storefront queries several slugs per facet (size / shoe-size ...)
			// joined with OR; normalise them to the two attributes we have.
			const slug = a.slug ?? "";
			const key = slug.includes("size") ? "size" : slug.startsWith("colo") ? "color" : slug;
			const set = c.attributes.get(key) ?? new Set<string>();
			for (const v of a.values ?? []) if (v) set.add(v);
			c.attributes.set(key, set);
		}
		w.AND?.forEach(visit);
		w.OR?.forEach(visit);
	};
	visit(vars.where);
	return c;
}

function matches(p: GoProduct, c: Criteria): boolean {
	if (c.categories.size > 0 && !c.categories.has(p.category)) return false;
	if (c.minPrice !== undefined && p.price < c.minPrice) return false;
	if (c.maxPrice !== undefined && p.price > c.maxPrice) return false;
	const sizes = c.attributes.get("size");
	if (sizes?.size && !p.variants.some((v) => v.inStock && sizes.has(sizeLabel(v.size)))) return false;
	const colors = c.attributes.get("color");
	if (colors?.size && !colors.has(slugify(p.color))) return false;
	return true;
}

function sortProducts(products: GoProduct[], sortBy?: ProductOrder | null): GoProduct[] {
	if (!sortBy?.field) return products; // Go order: relevance for search, else newest first
	const dir = sortBy.direction === "DESC" ? -1 : 1;
	const key = (p: GoProduct): number | string => {
		switch (sortBy.field) {
			case "PRICE":
			case "MINIMAL_PRICE":
				return p.priceCents;
			case "NAME":
				return p.name.toLowerCase();
			case "CREATED_AT":
			case "LAST_MODIFIED_AT":
			case "PUBLISHED_AT":
				return p.createdAt;
			default:
				return 0;
		}
	};
	return [...products].sort((a, b) => (key(a) < key(b) ? -dir : key(a) > key(b) ? dir : 0));
}

const encodeCursor = (offset: number) => Buffer.from(`offset:${offset}`).toString("base64url");
const decodeCursor = (cursor?: string | null) => {
	if (!cursor) return null;
	const n = Number(Buffer.from(cursor, "base64url").toString().replace("offset:", ""));
	return Number.isFinite(n) && n >= 0 ? n : null;
};

/**
 * Returns a Saleor product connection. The Go catalog is small (the gateway
 * serves up to 100 products per call), so filtering and paging happen here
 * on one fetched page. A larger catalog would push these filters into Go.
 */
async function productConnection(vars: ListingVars, extra: { category?: string } = {}) {
	const criteria = collectCriteria(vars);
	if (extra.category) criteria.categories.add(extra.category);
	const goCategory = criteria.categories.size === 1 ? [...criteria.categories][0] : undefined;

	const [products, categories] = await Promise.all([
		listProducts({ category: goCategory, query: vars.search ?? undefined }),
		listCategories(),
	]);
	const all = sortProducts(
		products.filter((p) => matches(p, criteria)),
		vars.sortBy,
	);

	// Forward (first/after) or backward (last/before) paging over offsets.
	let start = 0;
	let end = all.length;
	if (vars.last && !vars.first) {
		end = decodeCursor(vars.before) ?? all.length;
		start = Math.max(0, end - vars.last);
	} else {
		const after = decodeCursor(vars.after);
		start = after === null ? 0 : after + 1;
		end = Math.min(all.length, start + (vars.first ?? 24));
	}
	const page = all.slice(start, end);
	return {
		totalCount: all.length,
		edges: page.map((p, i) => ({ cursor: encodeCursor(start + i), node: toListItem(p, categories) })),
		pageInfo: {
			hasNextPage: end < all.length,
			hasPreviousPage: start > 0,
			startCursor: page.length ? encodeCursor(start) : null,
			endCursor: page.length ? encodeCursor(end - 1) : null,
		},
	};
}

// ---------------------------------------------------------------------------
// Handlers (Saleor operation name -> Go)
// ---------------------------------------------------------------------------

async function ProductList(vars: { first?: number | null }): Promise<ProductListQuery> {
	const [products, categories] = await Promise.all([
		listProducts({ take: vars.first ?? 9 }),
		listCategories(),
	]);
	return { products: { edges: products.map((p) => ({ node: toListItem(p, categories) })) } };
}

async function ProductListPaginated(vars: ListingVars): Promise<ProductListPaginatedQuery> {
	return { products: await productConnection(vars) };
}

async function categoryPage(vars: ListingVars & { slug: string }) {
	const categories = await listCategories();
	const category = categories.find((c) => c.slug === vars.slug);
	if (!category) return null;
	return { category, products: await productConnection(vars, { category: category.slug }) };
}

async function ProductListByCategory(vars: ListingVars & { slug: string }): Promise<ProductListByCategoryQuery> {
	const page = await categoryPage(vars);
	if (!page) return { category: null };
	return {
		category: {
			__typename: "Category",
			id: page.category.slug,
			name: page.category.name,
			slug: page.category.slug,
			description: null,
			seoDescription: `${page.category.name} sneakers from Stride.`,
			seoTitle: null,
			translation: null,
			backgroundImage: null,
			products: page.products,
		},
	} as ProductListByCategoryQuery;
}

async function ProductListByCategoryProducts(vars: ListingVars & { slug: string }) {
	const page = await categoryPage(vars);
	return { category: page ? { products: page.products } : null };
}

async function CategoriesBySlug(vars: { slugs: string[] }): Promise<CategoriesBySlugQuery> {
	const wanted = new Set(vars.slugs);
	const categories = await listCategories();
	return {
		categories: {
			edges: categories
				.filter((c) => wanted.has(c.slug))
				.map((c) => ({ node: { id: c.slug, slug: c.slug, name: c.name } })),
		},
	};
}

async function ProductDetails(vars: { slug: string }): Promise<ProductDetailsQuery> {
	const [product, categories] = await Promise.all([productBySlug(vars.slug), listCategories()]);
	return { product: product ? toProductDetails(product, categories) : null };
}

async function ProductVariantsForPdp(vars: { slug: string }): Promise<ProductVariantsForPdpQuery> {
	const product = await productBySlug(vars.slug);
	if (!product) return { product: null };
	return {
		product: {
			id: product.id,
			productVariants: {
				totalCount: product.variants.length,
				pageInfo: { hasNextPage: false, endCursor: null },
				edges: product.variants.map((v) => ({ node: toVariant(product, v) })),
			},
		},
	} as ProductVariantsForPdpQuery;
}

/** Variant IDs are SKUs, so `id` and `sku` resolve the same way. */
async function ProductVariantForPdp(vars: { id?: string | null; sku?: string | null }): Promise<ProductVariantForPdpQuery> {
	const sku = vars.sku ?? vars.id ?? "";
	const slug = slugFromSku(sku);
	const product = slug ? await productBySlug(slug) : null;
	const variant = product?.variants.find((v) => v.sku === sku);
	if (!product || !variant) return { productVariant: null };
	return {
		productVariant: { ...toVariant(product, variant), product: { id: product.id, slug: product.slug } },
	} as ProductVariantForPdpQuery;
}

/** One store, one currency. */
async function ChannelsList(): Promise<ChannelsListQuery> {
	return {
		channels: [
			{
				id: "default",
				name: "Stride",
				slug: process.env.NEXT_PUBLIC_DEFAULT_CHANNEL || "default",
				isActive: true,
				currencyCode: "USD",
				defaultCountry: { code: "US" },
			},
		],
	};
}

function menuCategory(c: GoCategory, level: number, categories: GoCategory[]) {
	return {
		id: `menu-${c.slug}`,
		name: c.name,
		level,
		url: null,
		translation: null,
		category: categoryNode(c.slug, categories),
		collection: null,
		page: null,
		children: [],
	};
}

/** Navbar = one entry per category; footer = a "Shop" column of categories. */
async function MenuGetBySlug(vars: { slug: string }): Promise<MenuGetBySlugQuery> {
	const categories = await listCategories();
	if (vars.slug === "navbar") {
		return { menu: { items: categories.map((c) => menuCategory(c, 0, categories)) } } as MenuGetBySlugQuery;
	}
	if (vars.slug === "footer") {
		return {
			menu: {
				items: [
					{
						id: "menu-shop",
						name: "Shop",
						level: 0,
						url: null,
						translation: null,
						category: null,
						collection: null,
						page: null,
						children: categories.map((c) => menuCategory(c, 1, categories)),
					},
				],
			},
		} as MenuGetBySlugQuery;
	}
	return { menu: null };
}

/** CMS pages live in code (CONTENT_PROVIDER=code) until the Go CMS exists. */
async function PageGetBySlug() {
	return { page: null };
}

async function StorefrontContentPages() {
	return { pages: { edges: [] } };
}

/**
 * The Go catalog has no curated collections yet, so every collection slug is
 * a virtual "newest sneakers" collection named after its slug
 * ("featured-products" -> "Featured products").
 */
async function ProductListByCollection(vars: ListingVars & { slug: string }) {
	const name = vars.slug.replace(/-/g, " ").replace(/^./, (ch) => ch.toUpperCase());
	const sortBy = vars.sortBy?.field === "COLLECTION" ? null : vars.sortBy;
	return {
		collection: {
			__typename: "Collection",
			id: vars.slug,
			name,
			slug: vars.slug,
			description: null,
			seoDescription: `${name} from Stride.`,
			seoTitle: null,
			translation: null,
			backgroundImage: null,
			products: await productConnection({ ...vars, sortBy }),
		},
	};
}

async function ProductListByCollectionProducts(vars: ListingVars & { slug: string }) {
	const { collection } = await ProductListByCollection(vars);
	return { collection: { products: collection.products } };
}

export const catalogOperations = {
	ProductList,
	ProductListPaginated,
	ProductListByCategory,
	ProductListByCategoryProducts,
	ProductListByCollection,
	ProductListByCollectionProducts,
	CategoriesBySlug,
	ProductDetails,
	ProductVariantsForPdp,
	ProductVariantForPdp,
	ChannelsList,
	MenuGetBySlug,
	PageGetBySlug,
	StorefrontContentPages,
} satisfies Record<string, (vars: never) => Promise<unknown>>;

