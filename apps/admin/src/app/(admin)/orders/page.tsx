import type { Metadata } from "next";
import Link from "next/link";
import { Card, Empty, PageHeader, StatusBadge } from "@/components/ui";
import { ORDER_STATUSES, STATUS_LABEL, date, money, shortId, type OrderStatus } from "@/lib/format";
import { listOrders } from "@/lib/queries";

export const metadata: Metadata = { title: "Orders" };

const PAGE_SIZE = 20;

export default async function OrdersPage({ searchParams }: { searchParams: Promise<{ status?: string; page?: string }> }) {
	const params = await searchParams;
	const status = ORDER_STATUSES.find((s) => s === params.status?.toUpperCase()) as OrderStatus | undefined;
	const page = Math.max(1, Number(params.page) || 1);
	const { items, total } = await listOrders(status, (page - 1) * PAGE_SIZE, PAGE_SIZE);
	const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
	const href = (s: OrderStatus | undefined, p = 1) => {
		const q = new URLSearchParams();
		if (s) q.set("status", s);
		if (p > 1) q.set("page", String(p));
		const qs = q.toString();
		return `/orders${qs ? `?${qs}` : ""}`;
	};

	return (
		<>
			<PageHeader title="Orders" subtitle={`${total} ${status ? STATUS_LABEL[status].toLowerCase() : ""} order${total === 1 ? "" : "s"}`} />
			<div className="mb-4 flex flex-wrap gap-2">
				{[undefined, ...ORDER_STATUSES].map((s) => (
					<Link
						key={s ?? "all"}
						href={href(s)}
						className={`rounded-full px-3 py-1.5 text-sm ${
							s === status ? "bg-neutral-900 text-white" : "bg-white text-neutral-700 ring-1 ring-inset ring-neutral-200 hover:bg-neutral-100"
						}`}
					>
						{s ? STATUS_LABEL[s] : "All"}
					</Link>
				))}
			</div>
			<Card className="overflow-x-auto">
				{items.length === 0 ? (
					<Empty>No orders here.</Empty>
				) : (
					<table className="w-full min-w-[640px] text-sm">
						<thead className="border-b border-neutral-200 text-left text-xs uppercase tracking-wide text-neutral-500">
							<tr>
								<th className="px-5 py-3 font-medium">Order</th>
								<th className="px-3 py-3 font-medium">Placed</th>
								<th className="px-3 py-3 font-medium">Customer</th>
								<th className="px-3 py-3 font-medium">Items</th>
								<th className="px-3 py-3 font-medium">Status</th>
								<th className="px-5 py-3 text-right font-medium">Total</th>
							</tr>
						</thead>
						<tbody className="divide-y divide-neutral-100">
							{items.map((o) => (
								<tr key={o.id} className="hover:bg-neutral-50">
									<td className="px-5 py-3">
										<Link href={`/orders/${o.id}`} className="font-mono text-xs font-medium underline-offset-2 hover:underline">
											#{shortId(o.id)}
										</Link>
									</td>
									<td className="px-3 py-3 text-neutral-600">{date(o.createdAt)}</td>
									<td className="max-w-[220px] truncate px-3 py-3">{o.email || "—"}</td>
									<td className="px-3 py-3 tabular-nums">{o.lines.reduce((n, l) => n + l.quantity, 0)}</td>
									<td className="px-3 py-3">
										<StatusBadge status={o.status} />
									</td>
									<td className="px-5 py-3 text-right font-medium tabular-nums">{money(o.totalCents, o.currency)}</td>
								</tr>
							))}
						</tbody>
					</table>
				)}
			</Card>
			{pages > 1 ? (
				<div className="mt-4 flex items-center justify-between text-sm">
					<span className="text-neutral-500">
						Page {page} of {pages}
					</span>
					<div className="flex gap-2">
						{page > 1 ? (
							<Link href={href(status, page - 1)} className="rounded-lg bg-white px-3 py-1.5 ring-1 ring-inset ring-neutral-200 hover:bg-neutral-100">
								Previous
							</Link>
						) : null}
						{page < pages ? (
							<Link href={href(status, page + 1)} className="rounded-lg bg-white px-3 py-1.5 ring-1 ring-inset ring-neutral-200 hover:bg-neutral-100">
								Next
							</Link>
						) : null}
					</div>
				</div>
			) : null}
		</>
	);
}
