import Link from "next/link";
import type { ReactNode } from "react";
import { STATUS_LABEL, type OrderStatus } from "@/lib/format";

export function PageHeader({ title, subtitle, action }: { title: string; subtitle?: string; action?: ReactNode }) {
	return (
		<div className="mb-6 flex flex-wrap items-end justify-between gap-4">
			<div>
				<h1 className="text-2xl font-semibold tracking-tight text-neutral-900">{title}</h1>
				{subtitle ? <p className="mt-1 text-sm text-neutral-500">{subtitle}</p> : null}
			</div>
			{action}
		</div>
	);
}

export function Card({ children, className = "" }: { children: ReactNode; className?: string }) {
	return <div className={`rounded-xl border border-neutral-200 bg-white ${className}`}>{children}</div>;
}

const STATUS_STYLE: Record<OrderStatus, string> = {
	PENDING: "bg-amber-50 text-amber-800 ring-amber-200",
	PAID: "bg-sky-50 text-sky-800 ring-sky-200",
	SHIPPED: "bg-violet-50 text-violet-800 ring-violet-200",
	DELIVERED: "bg-emerald-50 text-emerald-800 ring-emerald-200",
	CANCELLED: "bg-neutral-100 text-neutral-600 ring-neutral-200",
};

export function StatusBadge({ status }: { status: OrderStatus }) {
	return (
		<span className={`inline-flex rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset ${STATUS_STYLE[status]}`}>
			{STATUS_LABEL[status]}
		</span>
	);
}

export function ButtonLink({ href, children }: { href: string; children: ReactNode }) {
	return (
		<Link
			href={href}
			className="inline-flex items-center rounded-lg bg-neutral-900 px-3.5 py-2 text-sm font-medium text-white hover:bg-neutral-700"
		>
			{children}
		</Link>
	);
}

export const inputClass =
	"w-full rounded-lg border border-neutral-300 bg-white px-3 py-2 text-sm text-neutral-900 placeholder:text-neutral-400 focus:border-neutral-900 focus:outline-none focus:ring-1 focus:ring-neutral-900";

export function Field({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
	return (
		<label className="block">
			<span className="mb-1 block text-sm font-medium text-neutral-700">{label}</span>
			{children}
			{hint ? <span className="mt-1 block text-xs text-neutral-500">{hint}</span> : null}
		</label>
	);
}

export function Empty({ children }: { children: ReactNode }) {
	return <p className="px-4 py-10 text-center text-sm text-neutral-500">{children}</p>;
}
