import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { ActionForm } from "@/components/action-form";
import { Card, PageHeader, StatusBadge } from "@/components/ui";
import { date, money, shortId, sizeLabel, type OrderStatus } from "@/lib/format";
import { getOrder } from "@/lib/queries";
import { updateStatus } from "./actions";

export const metadata: Metadata = { title: "Order" };

/** The next steps the Go order lifecycle allows from each status. */
const NEXT: Record<OrderStatus, { status: OrderStatus; label: string; danger?: boolean; confirm?: string }[]> = {
	PENDING: [
		{ status: "PAID", label: "Mark as paid", confirm: "Mark this order as paid without a Stripe payment?" },
		{ status: "CANCELLED", label: "Cancel order", danger: true, confirm: "Cancel this order? Its stock goes back on sale." },
	],
	PAID: [
		{ status: "SHIPPED", label: "Mark as shipped" },
		{
			status: "CANCELLED",
			label: "Cancel order",
			danger: true,
			confirm: "Cancel this paid order? Stock goes back on sale. Refund the payment in the Stripe dashboard.",
		},
	],
	SHIPPED: [{ status: "DELIVERED", label: "Mark as delivered" }],
	DELIVERED: [],
	CANCELLED: [],
};

export default async function OrderPage({ params }: { params: Promise<{ id: string }> }) {
	const { id } = await params;
	const order = await getOrder(id);
	if (!order) notFound();
	const a = order.shippingAddress;
	const c = order.currency;

	return (
		<>
			<Link href="/orders" className="text-sm text-neutral-500 hover:text-neutral-900">
				← Orders
			</Link>
			<PageHeader
				title={`Order #${shortId(order.id)}`}
				subtitle={`Placed ${date(order.createdAt)} · updated ${date(order.updatedAt)}`}
				action={<StatusBadge status={order.status} />}
			/>
			<div className="grid gap-6 lg:grid-cols-3">
				<Card className="lg:col-span-2">
					<ul className="divide-y divide-neutral-100">
						{order.lines.map((l) => (
							<li key={l.sku} className="flex items-center justify-between gap-4 px-5 py-3 text-sm">
								<div className="min-w-0">
									<p className="truncate font-medium">{l.name}</p>
									<p className="text-xs text-neutral-500">
										US {sizeLabel(l.size)} · {l.sku} · {l.quantity} × {money(l.unitPriceCents, c)}
									</p>
								</div>
								<span className="font-medium tabular-nums">{money(l.totalCents, c)}</span>
							</li>
						))}
					</ul>
					<dl className="space-y-1 border-t border-neutral-200 px-5 py-4 text-sm">
						<div className="flex justify-between">
							<dt className="text-neutral-500">Subtotal</dt>
							<dd className="tabular-nums">{money(order.subtotalCents, c)}</dd>
						</div>
						<div className="flex justify-between">
							<dt className="text-neutral-500">Shipping{order.shippingMethod ? ` (${order.shippingMethod.name})` : ""}</dt>
							<dd className="tabular-nums">{order.shippingCents === 0 ? "Free" : money(order.shippingCents, c)}</dd>
						</div>
						<div className="flex justify-between pt-1 text-base font-semibold">
							<dt>Total</dt>
							<dd className="tabular-nums">{money(order.totalCents, c)}</dd>
						</div>
					</dl>
				</Card>

				<div className="space-y-6">
					<Card className="p-5 text-sm">
						<h2 className="font-medium">Customer</h2>
						<p className="mt-2">{order.email || "—"}</p>
						<p className="mt-1 font-mono text-xs text-neutral-500">Account {order.accountId}</p>
						<h2 className="mt-4 font-medium">Ship to</h2>
						{a ? (
							<address className="mt-2 not-italic leading-6 text-neutral-700">
								{a.firstName} {a.lastName}
								{a.company ? <><br />{a.company}</> : null}
								<br />
								{a.street1}
								{a.street2 ? <>, {a.street2}</> : null}
								<br />
								{a.city}
								{a.countryArea ? `, ${a.countryArea}` : ""} {a.postalCode}
								<br />
								{a.country}
								{a.phone ? <><br />{a.phone}</> : null}
							</address>
						) : (
							<p className="mt-2 text-neutral-500">No address (placed before checkout collected one).</p>
						)}
					</Card>

					<Card className="p-5">
						<h2 className="font-medium">Update status</h2>
						{NEXT[order.status].length === 0 ? (
							<p className="mt-2 text-sm text-neutral-500">This order is final.</p>
						) : (
							<div className="mt-1 space-y-1">
								{NEXT[order.status].map((step) => (
									<ActionForm
										key={step.status}
										action={updateStatus}
										submitLabel={step.label}
										variant={step.danger ? "danger" : "primary"}
										confirm={step.confirm}
									>
										<input type="hidden" name="id" value={order.id} />
										<input type="hidden" name="status" value={step.status} />
									</ActionForm>
								))}
							</div>
						)}
					</Card>
				</div>
			</div>
		</>
	);
}
