import { Field, inputClass } from "@/components/ui";
import type { Product } from "@/lib/queries";

/** Fields shared by the create and edit forms. */
export function ProductFields({
	product,
	categories,
}: {
	product?: Product;
	categories: { slug: string; name: string }[];
}) {
	return (
		<div className="grid gap-4 sm:grid-cols-2">
			<Field label="Name">
				<input name="name" required maxLength={120} defaultValue={product?.name} className={inputClass} />
			</Field>
			<Field label="Colour">
				<input name="color" maxLength={60} defaultValue={product?.color} placeholder="Chalk White" className={inputClass} />
			</Field>
			<Field label="Category">
				<select name="category" required defaultValue={product?.category ?? ""} className={inputClass}>
					<option value="" disabled>
						Choose…
					</option>
					{categories.map((c) => (
						<option key={c.slug} value={c.slug}>
							{c.name}
						</option>
					))}
				</select>
			</Field>
			<Field label="Price (USD)">
				<input
					name="price"
					required
					inputMode="decimal"
					defaultValue={product ? (product.priceCents / 100).toFixed(2) : ""}
					placeholder="119.00"
					className={inputClass}
				/>
			</Field>
			<div className="sm:col-span-2">
				<Field label="Description">
					<textarea name="description" rows={3} maxLength={5000} defaultValue={product?.description} className={inputClass} />
				</Field>
			</div>
			<div className="sm:col-span-2">
				<Field label="Photos" hint="One per line: https://… | alt text. The first photo is the main one.">
					<textarea
						name="images"
						rows={3}
						defaultValue={product?.images.map((i) => `${i.url}${i.alt ? ` | ${i.alt}` : ""}`).join("\n")}
						className={`${inputClass} font-mono text-xs`}
					/>
				</Field>
			</div>
		</div>
	);
}
