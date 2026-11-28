import type { Metadata } from "next";
import Link from "next/link";
import { ButtonLink, Card, Empty, PageHeader } from "@/components/ui";
import { money } from "@/lib/format";
import { listProducts } from "@/lib/queries";

export const metadata: Metadata = { title: "Products" };

export default async function ProductsPage() {
	const products = await listProducts();
	return (
		<>
			<PageHeader
				title="Products"
				subtitle={`${products.length} sneakers`}
				action={<ButtonLink href="/products/new">New product</ButtonLink>}
			/>
			<Card className="overflow-x-auto">
				{products.length === 0 ? (
					<Empty>No products yet.</Empty>
				) : (
					<table className="w-full min-w-[640px] text-sm">
						<thead className="border-b border-neutral-200 text-left text-xs uppercase tracking-wide text-neutral-500">
							<tr>
								<th className="px-5 py-3 font-medium">Product</th>
								<th className="px-3 py-3 font-medium">Category</th>
								<th className="px-3 py-3 font-medium">Price</th>
								<th className="px-3 py-3 font-medium">Sizes</th>
								<th className="px-5 py-3 text-right font-medium">In stock</th>
							</tr>
						</thead>
						<tbody className="divide-y divide-neutral-100">
							{products.map((p) => {
								const pairs = p.variants.reduce((n, v) => n + v.stock, 0);
								const soldOut = p.variants.filter((v) => v.stock === 0).length;
								const image = p.images[0];
								return (
									<tr key={p.id} className="hover:bg-neutral-50">
										<td className="px-5 py-3">
											<Link href={`/products/${p.id}`} className="flex items-center gap-3">
												{image ? (
													// eslint-disable-next-line @next/next/no-img-element
													<img src={image.url} alt="" className="h-10 w-10 rounded-md object-cover" />
												) : (
													<span className="h-10 w-10 rounded-md bg-neutral-100" />
												)}
												<span>
													<span className="block font-medium">{p.name}</span>
													<span className="block text-xs text-neutral-500">{p.color || p.slug}</span>
												</span>
											</Link>
										</td>
										<td className="px-3 py-3 capitalize">{p.category}</td>
										<td className="px-3 py-3 tabular-nums">{money(p.priceCents, p.currency)}</td>
										<td className="px-3 py-3 text-neutral-600">
											{p.variants.length}
											{soldOut ? <span className="ml-1 text-xs text-red-700">({soldOut} sold out)</span> : null}
										</td>
										<td className={`px-5 py-3 text-right tabular-nums ${pairs === 0 ? "text-red-700" : ""}`}>{pairs} pairs</td>
									</tr>
								);
							})}
						</tbody>
					</table>
				)}
			</Card>
		</>
	);
}
