"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import type { ActionResult } from "@/components/action-form";
import { actionError, adminGql } from "@/lib/gateway";

/** "119.00" or "119" -> 11900 cents; null when not a positive amount. */
function toCents(value: FormDataEntryValue | null): number | null {
	const n = Number(String(value ?? "").replace(/[$,\s]/g, ""));
	return Number.isFinite(n) && n > 0 ? Math.round(n * 100) : null;
}

/** One image per line: "https://… | alt text". */
function parseImages(value: FormDataEntryValue | null) {
	return String(value ?? "")
		.split("\n")
		.map((line) => line.trim())
		.filter(Boolean)
		.map((line) => {
			const [url = "", ...alt] = line.split("|");
			return { url: url.trim(), alt: alt.join("|").trim() };
		});
}

function refresh(id?: string) {
	revalidatePath("/products");
	revalidatePath("/");
	if (id) revalidatePath(`/products/${id}`);
}

export async function updateProduct(_prev: ActionResult, form: FormData): Promise<ActionResult> {
	const id = String(form.get("id") ?? "");
	const priceCents = toCents(form.get("price"));
	if (priceCents === null) return { ok: false, message: "Enter a price above zero, like 119.00." };
	try {
		await adminGql(`mutation($id: String!, $i: ProductUpdateInput!) { updateProduct(id: $id, input: $i) { id } }`, {
			id,
			i: {
				name: String(form.get("name") ?? ""),
				description: String(form.get("description") ?? ""),
				color: String(form.get("color") ?? ""),
				category: String(form.get("category") ?? ""),
				priceCents,
				images: parseImages(form.get("images")),
			},
		});
	} catch (error) {
		return { ok: false, message: actionError(error) };
	}
	refresh(id);
	return { ok: true, message: "Saved." };
}

export async function setStock(_prev: ActionResult, form: FormData): Promise<ActionResult> {
	const id = String(form.get("id") ?? "");
	const updates = [...form.entries()]
		.filter(([key]) => key.startsWith("stock:"))
		.map(([key, value]) => ({ sku: key.slice("stock:".length), stock: Number(value) }));
	if (updates.some((u) => !Number.isInteger(u.stock) || u.stock < 0)) {
		return { ok: false, message: "Stock must be a whole number, zero or more." };
	}
	try {
		for (const u of updates) {
			await adminGql(`mutation($s: String!, $n: Int!) { setStock(sku: $s, stock: $n) { id } }`, { s: u.sku, n: u.stock });
		}
	} catch (error) {
		return { ok: false, message: actionError(error) };
	}
	refresh(id);
	return { ok: true, message: "Stock updated." };
}

export async function addSize(_prev: ActionResult, form: FormData): Promise<ActionResult> {
	const id = String(form.get("id") ?? "");
	const size = Number(form.get("size"));
	const stock = Number(form.get("stock") ?? 0);
	if (!Number.isFinite(size) || !Number.isInteger(stock) || stock < 0) {
		return { ok: false, message: "Enter a size like 9.5 and a whole-number stock." };
	}
	try {
		await adminGql(`mutation($p: String!, $s: Float!, $n: Int!) { addProductSize(productId: $p, size: $s, stock: $n) { id } }`, {
			p: id,
			s: size,
			n: stock,
		});
	} catch (error) {
		return { ok: false, message: actionError(error) };
	}
	refresh(id);
	return { ok: true, message: `Added US ${size}.` };
}

export async function createProduct(_prev: ActionResult, form: FormData): Promise<ActionResult> {
	const priceCents = toCents(form.get("price"));
	if (priceCents === null) return { ok: false, message: "Enter a price above zero, like 119.00." };
	const from = Number(form.get("sizeFrom"));
	const to = Number(form.get("sizeTo"));
	const stock = Number(form.get("stock") ?? 0);
	if (!(from >= 1 && to <= 20 && from <= to) || !Number.isInteger(stock) || stock < 0) {
		return { ok: false, message: "Check the size range (1-20) and the starting stock." };
	}
	const variants = [];
	for (let s = from; s <= to + 1e-9; s += 0.5) variants.push({ size: Math.round(s * 2) / 2, stock });

	let id: string;
	try {
		const data = await adminGql<{ createProduct: { id: string } }>(
			`mutation($i: ProductInput!) { createProduct(product: $i) { id } }`,
			{
				i: {
					name: String(form.get("name") ?? ""),
					slug: String(form.get("slug") ?? "").trim() || null,
					description: String(form.get("description") ?? ""),
					color: String(form.get("color") ?? ""),
					category: String(form.get("category") ?? ""),
					priceCents,
					variants,
					images: parseImages(form.get("images")),
				},
			},
		);
		id = data.createProduct.id;
	} catch (error) {
		return { ok: false, message: actionError(error) };
	}
	refresh();
	redirect(`/products/${id}`);
}
