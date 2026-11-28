import type { Metadata } from "next";
import Link from "next/link";
import { ActionForm } from "@/components/action-form";
import { Card, Field, PageHeader, inputClass } from "@/components/ui";
import { listCategories } from "@/lib/queries";
import { createProduct } from "../actions";
import { ProductFields } from "../product-fields";

export const metadata: Metadata = { title: "New product" };

export default async function NewProductPage() {
	const categories = await listCategories();
	return (
		<>
			<Link href="/products" className="text-sm text-neutral-500 hover:text-neutral-900">
				← Products
			</Link>
			<PageHeader title="New product" subtitle="Sizes get their own stock and SKU, e.g. PACE-RUNNER-9.5." />
			<Card className="max-w-3xl p-5">
				<ActionForm action={createProduct} submitLabel="Create product">
					<ProductFields categories={categories} />
					<div className="mt-4 grid gap-4 sm:grid-cols-4">
						<Field label="Slug" hint="Optional; made from the name.">
							<input name="slug" pattern="[a-z0-9]+(-[a-z0-9]+)*" placeholder="pace-runner" className={inputClass} />
						</Field>
						<Field label="Sizes from (US)">
							<input name="sizeFrom" type="number" min={1} max={20} step={0.5} defaultValue={7} className={inputClass} />
						</Field>
						<Field label="to">
							<input name="sizeTo" type="number" min={1} max={20} step={0.5} defaultValue={12} className={inputClass} />
						</Field>
						<Field label="Pairs per size">
							<input name="stock" type="number" min={0} step={1} defaultValue={5} className={inputClass} />
						</Field>
					</div>
				</ActionForm>
			</Card>
		</>
	);
}
