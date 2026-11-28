import Link from "next/link";
import { Card, Empty, PageHeader, StatusBadge } from "@/components/ui";
import { STATUS_LABEL, date, money, shortId, sizeLabel } from "@/lib/format";
import { listOrders, listProducts, orderStats } from "@/lib/queries";

const LOW_STOCK = 2;

export default async function DashboardPage() {
	const [stats, recent, products] = await Promise.all([orderStats(), listOrders(undefined, 0, 6), listProducts()]);
	const count = (s: string) => stats.byStatus.find((b) => b.status === s)?.orders ?? 0;
	const lowStock = products
		.flatMap((p) => p.variants.map((v) => ({ product: p, variant: v })))
		.filter(({ variant }) => variant.stock <= LOW_STOCK)
		.sort((a, b) => a.variant.stock - b.variant.stock)
		.slice(0, 8);

	const tiles = [
		{ label: "Revenue", value: money(stats.revenueCents, stats.currency), hint: "Paid, shipped and delivered" },
		{ label: "To ship", value: String(count("PAID")), hint: "Paid, not shipped yet", href: "/orders?status=PAID" },
		{ label: "Awaiting payment", value: String(count("PENDING")), hint: "Cancelled after 30 minutes", href: "/orders?status=PENDING" },
		{ label: "Products", value: String(products.length), hint: `${lowStock.length} sizes running low` },
	];

	return (
		<>
			<PageHeader title="Dashboard" subtitle="How the store is doing right now." />
			<div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
				{tiles.map((t) => {
					const body = (
						<Card className="h-full p-5">
							<p className="text-sm text-neutral-500">{t.label}</p>
							<p className="mt-2 text-2xl font-semibold tabular-nums">{t.value}</p>
							<p className="mt-1 text-xs text-neutral-500">{t.hint}</p>
						</Card>
					);
					return t.href ? (
						<Link key={t.label} href={t.href} className="block hover:opacity-90">
							{body}
						</Link>
					) : (
						<div key={t.label}>{body}</div>
					);
				})}
			</div>

			<div className="mt-6 grid gap-6 lg:grid-cols-3">
				<Card className="lg:col-span-2">
					<div className="flex items-center justify-between border-b border-neutral-200 px-5 py-3">
						<h2 className="font-medium">Recent orders</h2>
						<Link href="/orders" className="text-sm text-neutral-500 hover:text-neutral-900">
							View all
						</Link>
					</div>
					{recent.items.length === 0 ? (
						<Empty>No orders yet.</Empty>
					) : (
						<ul className="divide-y divide-neutral-100">
							{recent.items.map((o) => (
								<li key={o.id}>
									<Link href={`/orders/${o.id}`} className="flex items-center gap-4 px-5 py-3 hover:bg-neutral-50">
										<span className="font-mono text-xs text-neutral-500">#{shortId(o.id)}</span>
										<span className="min-w-0 flex-1 truncate text-sm">{o.email || "—"}</span>
										<span className="hidden text-xs text-neutral-500 sm:inline">{date(o.createdAt)}</span>
										<StatusBadge status={o.status} />
										<span className="w-20 text-right text-sm font-medium tabular-nums">{money(o.totalCents, o.currency)}</span>
									</Link>
								</li>
							))}
						</ul>
					)}
				</Card>

				<Card>
					<div className="border-b border-neutral-200 px-5 py-3">
						<h2 className="font-medium">Low stock</h2>
						<p className="text-xs text-neutral-500">Sizes with {LOW_STOCK} pairs or fewer</p>
					</div>
					{lowStock.length === 0 ? (
						<Empty>Every size is well stocked.</Empty>
					) : (
						<ul className="divide-y divide-neutral-100">
							{lowStock.map(({ product, variant }) => (
								<li key={variant.sku}>
									<Link href={`/products/${product.id}`} className="flex items-center justify-between px-5 py-2.5 text-sm hover:bg-neutral-50">
										<span className="truncate">
											{product.name} <span className="text-neutral-500">· US {sizeLabel(variant.size)}</span>
										</span>
										<span className={`font-medium tabular-nums ${variant.stock === 0 ? "text-red-700" : "text-amber-700"}`}>
											{variant.stock === 0 ? "Sold out" : `${variant.stock} left`}
										</span>
									</Link>
								</li>
							))}
						</ul>
					)}
				</Card>
			</div>

			<Card className="mt-6 p-5">
				<h2 className="font-medium">Orders by status</h2>
				<div className="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-5">
					{stats.byStatus.map((s) => (
						<Link key={s.status} href={`/orders?status=${s.status}`} className="rounded-lg bg-neutral-50 p-3 hover:bg-neutral-100">
							<p className="text-xs text-neutral-500">{STATUS_LABEL[s.status]}</p>
							<p className="mt-1 text-lg font-semibold tabular-nums">{s.orders}</p>
							<p className="text-xs text-neutral-500 tabular-nums">{money(s.totalCents, stats.currency)}</p>
						</Link>
					))}
				</div>
			</Card>
		</>
	);
}
