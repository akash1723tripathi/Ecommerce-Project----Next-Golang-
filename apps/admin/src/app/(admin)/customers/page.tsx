import type { Metadata } from "next";
import Link from "next/link";
import { Card, Empty, PageHeader } from "@/components/ui";
import { date } from "@/lib/format";
import { adminGql } from "@/lib/gateway";

export const metadata: Metadata = { title: "Customers" };

const PAGE_SIZE = 50;

type Account = { id: string; name: string; email: string; role: "ADMIN" | "CUSTOMER"; createdAt: string; orders: { id: string }[] };

export default async function CustomersPage({ searchParams }: { searchParams: Promise<{ page?: string }> }) {
	const page = Math.max(1, Number((await searchParams).page) || 1);
	const { accounts } = await adminGql<{ accounts: Account[] }>(
		`query($p: PaginationInput) { accounts(pagination: $p) { id name email role createdAt orders { id } } }`,
		{ p: { skip: (page - 1) * PAGE_SIZE, take: PAGE_SIZE } },
	);
	return (
		<>
			<PageHeader title="Customers" subtitle="Everyone with an account." />
			<Card className="overflow-x-auto">
				{accounts.length === 0 ? (
					<Empty>No accounts{page > 1 ? " on this page" : ""}.</Empty>
				) : (
					<table className="w-full min-w-[560px] text-sm">
						<thead className="border-b border-neutral-200 text-left text-xs uppercase tracking-wide text-neutral-500">
							<tr>
								<th className="px-5 py-3 font-medium">Name</th>
								<th className="px-3 py-3 font-medium">Email</th>
								<th className="px-3 py-3 font-medium">Joined</th>
								<th className="px-5 py-3 text-right font-medium">Orders</th>
							</tr>
						</thead>
						<tbody className="divide-y divide-neutral-100">
							{accounts.map((a) => (
								<tr key={a.id}>
									<td className="px-5 py-3 font-medium">
										{a.name}
										{a.role === "ADMIN" ? (
											<span className="ml-2 rounded-full bg-neutral-900 px-2 py-0.5 text-xs font-medium text-white">Admin</span>
										) : null}
									</td>
									<td className="max-w-[260px] truncate px-3 py-3">{a.email}</td>
									<td className="px-3 py-3 text-neutral-600">{date(a.createdAt)}</td>
									<td className="px-5 py-3 text-right tabular-nums">{a.orders.length}</td>
								</tr>
							))}
						</tbody>
					</table>
				)}
			</Card>
			<div className="mt-4 flex justify-end gap-2 text-sm">
				{page > 1 ? (
					<Link href={`/customers?page=${page - 1}`} className="rounded-lg bg-white px-3 py-1.5 ring-1 ring-inset ring-neutral-200 hover:bg-neutral-100">
						Previous
					</Link>
				) : null}
				{accounts.length === PAGE_SIZE ? (
					<Link href={`/customers?page=${page + 1}`} className="rounded-lg bg-white px-3 py-1.5 ring-1 ring-inset ring-neutral-200 hover:bg-neutral-100">
						Next
					</Link>
				) : null}
			</div>
		</>
	);
}
