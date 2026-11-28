import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { ActionForm } from "@/components/action-form";
import { Card, Field, PageHeader, inputClass } from "@/components/ui";
import { date, sizeLabel } from "@/lib/format";
import { getProduct, listCategories } from "@/lib/queries";
import { addSize, setStock, updateProduct } from "../actions";
import { ProductFields } from "../product-fields";

export const metadata: Metadata = { title: "Edit product" };

export default async function ProductPage({ params }: { params: Promise<{ id: string }> }) {
	const { id } = await params;
	const [product, categories] = await Promise.all([getProduct(id), listCategories()]);
	if (!product) notFound();
	const storefront = process.env.STOREFRONT_URL ?? "";

	return (
		<>
			<Link href="/products" className="text-sm text-neutral-500 hover:text-neutral-900">
				← Products
			</Link>
			<PageHeader
				title={product.name}
				subtitle={`/${product.slug} · added ${date(product.createdAt)}`}
				action={
					<a
						href={`${storefront}/en/default/products/${product.slug}`}
						target="_blank"
						rel="noreferrer"
						className="text-sm text-neutral-600 underline underline-offset-2 hover:text-neutral-900"
					>
						View in store
					</a>
				}
			/>
			<div className="grid gap-6 lg:grid-cols-3">
				<Card className="p-5 lg:col-span-2">
					<h2 className="mb-4 font-medium">Details</h2>
					<ActionForm action={updateProduct} submitLabel="Save details">
						<input type="hidden" name="id" value={product.id} />
						<ProductFields product={product} categories={categories} />
					</ActionForm>
				</Card>

				<div className="space-y-6">
					<Card className="p-5">
						<h2 className="font-medium">Stock by size</h2>
						<p className="mt-1 text-xs text-neutral-500">Pairs on hand. Paid and pending orders are already taken out.</p>
						<ActionForm action={setStock} submitLabel="Save stock" className="mt-4">
							<input type="hidden" name="id" value={product.id} />
							<div className="grid grid-cols-3 gap-2">
								{product.variants.map((v) => (
									<label key={v.sku} className="block">
										<span className="mb-1 block text-xs text-neutral-500">US {sizeLabel(v.size)}</span>
										<input
											name={`stock:${v.sku}`}
											type="number"
											min={0}
											step={1}
											defaultValue={v.stock}
											className={`${inputClass} tabular-nums ${v.stock === 0 ? "border-red-300" : ""}`}
										/>
									</label>
								))}
							</div>
						</ActionForm>
					</Card>

					<Card className="p-5">
						<h2 className="font-medium">Add a size</h2>
						<ActionForm action={addSize} submitLabel="Add size" variant="secondary" className="mt-3">
							<input type="hidden" name="id" value={product.id} />
							<div className="grid grid-cols-2 gap-3">
								<Field label="US size">
									<input name="size" type="number" min={1} max={20} step={0.5} required className={inputClass} />
								</Field>
								<Field label="Stock">
									<input name="stock" type="number" min={0} step={1} defaultValue={0} className={inputClass} />
								</Field>
							</div>
						</ActionForm>
					</Card>
				</div>
			</div>
		</>
	);
}
