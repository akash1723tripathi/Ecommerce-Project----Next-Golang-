import Link from "next/link";
import type { ReactNode } from "react";
import { adminGql } from "@/lib/gateway";
import { signOut } from "../login/actions";

const NAV = [
	{ href: "/", label: "Dashboard" },
	{ href: "/orders", label: "Orders" },
	{ href: "/products", label: "Products" },
	{ href: "/customers", label: "Customers" },
];

export default async function AdminLayout({ children }: { children: ReactNode }) {
	const { me } = await adminGql<{ me: { name: string; email: string } | null }>(`{ me { name email } }`);
	const storefront = process.env.STOREFRONT_URL ?? "/";
	return (
		<div className="flex min-h-screen flex-col md:flex-row">
			<aside className="border-b border-neutral-200 bg-white md:sticky md:top-0 md:h-screen md:w-56 md:shrink-0 md:border-b-0 md:border-r">
				<div className="flex items-center justify-between px-5 py-4 md:block">
					<Link href="/" className="text-lg font-black italic tracking-tight">
						/ STRIDE <span className="text-sm font-medium not-italic text-neutral-500">Admin</span>
					</Link>
				</div>
				<nav className="flex gap-1 overflow-x-auto px-3 pb-3 md:flex-col md:pb-0">
					{NAV.map((item) => (
						<Link
							key={item.href}
							href={item.href}
							className="whitespace-nowrap rounded-lg px-3 py-2 text-sm font-medium text-neutral-700 hover:bg-neutral-100 hover:text-neutral-900"
						>
							{item.label}
						</Link>
					))}
				</nav>
				<div className="hidden px-5 py-4 text-xs text-neutral-500 md:absolute md:bottom-0 md:block md:w-56">
					<p className="truncate font-medium text-neutral-700">{me?.name}</p>
					<p className="truncate">{me?.email}</p>
					<div className="mt-3 flex items-center gap-3">
						<a href={storefront} className="underline underline-offset-2 hover:text-neutral-900">
							View store
						</a>
						<form action={signOut}>
							<button className="underline underline-offset-2 hover:text-neutral-900">Sign out</button>
						</form>
					</div>
				</div>
			</aside>
			<main className="min-w-0 flex-1 px-4 py-6 md:px-8 md:py-8">
				<div className="mx-auto max-w-6xl">{children}</div>
				<form action={signOut} className="mt-10 md:hidden">
					<button className="text-sm text-neutral-500 underline underline-offset-2">Sign out</button>
				</form>
			</main>
		</div>
	);
}
