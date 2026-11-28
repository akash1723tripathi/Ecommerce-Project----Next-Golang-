import "server-only";

import {
	AttributeInputTypeEnum,
	ProductMediaType,
	type ProductDetailsQuery,
	type ProductListItemFragment,
	type VariantDetailsFragment,
} from "@/gql/graphql";
import type { GoCategory, GoProduct, GoVariant } from "./catalog";

/**
 * Go catalog -> Saleor response shapes. The UI was written against Saleor's
 * generated types, so mapping here lets every page and component stay as is.
 * Fields the Go catalog does not have (translations, merchandising
 * attributes, category art) are returned as null, which Saleor also allows.
 */

const money = (amount: number, currency: string) => ({ gross: { amount, currency } });

/** "Chalk White" -> "chalk-white", matching the storefront's facet slugs. */
export function slugify(text: string): string {
	return text
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, "-")
		.replace(/^-+|-+$/g, "");
}

/** US 9.5 -> "9.5" (whole sizes keep a trailing ".0" off: "9"). */
export function sizeLabel(size: number): string {
	return Number.isInteger(size) ? String(size) : size.toFixed(1);
}

/** Saleor stores rich text as Editor.js JSON; the Go catalog has plain text. */
export function editorJs(text: string): string | null {
	if (!text) return null;
	return JSON.stringify({
		time: 0,
		blocks: text
			.split(/\n{2,}/)
			.filter(Boolean)
			.map((paragraph, i) => ({ id: `p${i}`, type: "paragraph", data: { text: paragraph } })),
		version: "2.28.0",
	});
}

export function categoryNode(slug: string, categories: GoCategory[]) {
	const name = categories.find((c) => c.slug === slug)?.name ?? slug.charAt(0).toUpperCase() + slug.slice(1);
	return { id: slug, slug, name, translation: null };
}

const sizeAttribute = {
	name: "Size",
	slug: "size",
	inputType: AttributeInputTypeEnum.Dropdown,
	translation: null,
};

function sizeValue(v: GoVariant) {
	const label = sizeLabel(v.size);
	return { name: label, slug: label, value: label, translation: null, file: null };
}

function media(p: GoProduct) {
	return p.images.map((img) => ({
		url: img.url,
		url256: img.url,
		url512: img.url,
		url1024: img.url,
		alt: img.alt,
		type: ProductMediaType.Image,
	}));
}

export function toListItem(p: GoProduct, categories: GoCategory[]): ProductListItemFragment {
	const image = p.images[0];
	const price = money(p.price, p.currency);
	return {
		__typename: "Product",
		id: p.id,
		name: p.name,
		slug: p.slug,
		created: p.createdAt,
		translation: null,
		pricing: {
			priceRange: { start: price, stop: price },
			priceRangeUndiscounted: { start: price, stop: price },
		},
		category: {
			...categoryNode(p.category, categories),
			backgroundImage: null,
			backgroundImage256: null,
			backgroundImage512: null,
		},
		thumbnail: image ? { url: image.url, alt: image.alt } : null,
		thumbnail256: image ? { url: image.url } : null,
		thumbnail512: image ? { url: image.url } : null,
		bestseller: null,
		pulseBestseller: null,
		productVariants: {
			totalCount: p.variants.length,
			edges: p.variants.map((v) => ({
				node: {
					id: v.sku,
					selectionAttributes: [{ attribute: sizeAttribute, values: [sizeValue(v)] }],
				},
			})),
		},
	} as ProductListItemFragment;
}

export function toVariant(p: GoProduct, v: GoVariant): VariantDetailsFragment {
	const price = money(p.price, p.currency);
	return {
		__typename: "ProductVariant",
		id: v.sku,
		name: `US ${sizeLabel(v.size)}`,
		sku: v.sku,
		quantityAvailable: v.stock,
		translation: null,
		selectionAttributes: [{ attribute: sizeAttribute, values: [sizeValue(v)] }],
		nonSelectionAttributes: [],
		media: media(p),
		pricing: { price, priceUndiscounted: price },
	} as VariantDetailsFragment;
}

type ProductDetails = NonNullable<ProductDetailsQuery["product"]>;

export function toProductDetails(p: GoProduct, categories: GoCategory[]): ProductDetails {
	const image = p.images[0];
	const price = money(p.price, p.currency);
	const color = p.color
		? [
				{
					attribute: { name: "Color", slug: "color", translation: null },
					choice: { name: p.color, slug: slugify(p.color), translation: null },
				},
			]
		: [];
	return {
		__typename: "Product",
		id: p.id,
		name: p.name,
		slug: p.slug,
		description: editorJs(p.description),
		seoTitle: null,
		seoDescription: p.description || null,
		isAvailable: p.inStock,
		translation: null,
		thumbnail: image ? { url: image.url, alt: image.alt } : null,
		media: media(p),
		category: categoryNode(p.category, categories),
		productType: { slug: "sneaker" },
		productVariants: { totalCount: p.variants.length },
		bestseller: null,
		pulseBestseller: null,
		assignedAttributes: color,
		pricing: { priceRange: { start: price, stop: price } },
	} as unknown as ProductDetails;
}
