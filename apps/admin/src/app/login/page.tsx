import type { Metadata } from "next";
import { ActionForm } from "@/components/action-form";
import { Field, inputClass } from "@/components/ui";
import { signIn } from "./actions";

export const metadata: Metadata = { title: "Sign in" };

export default async function LoginPage({ searchParams }: { searchParams: Promise<{ error?: string }> }) {
	const { error } = await searchParams;
	return (
		<main className="flex min-h-screen items-center justify-center px-4">
			<div className="w-full max-w-sm">
				<p className="mb-6 text-center text-lg font-black italic tracking-tight">
					/ STRIDE <span className="font-medium not-italic text-neutral-500">Admin</span>
				</p>
				<div className="rounded-xl border border-neutral-200 bg-white p-6 shadow-sm">
					<h1 className="text-lg font-semibold">Sign in</h1>
					<p className="mt-1 text-sm text-neutral-500">Use an account with admin access.</p>
					{error === "session" ? (
						<p className="mt-3 rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800">
							Your session ended. Please sign in again.
						</p>
					) : null}
					<ActionForm action={signIn} submitLabel="Sign in" className="mt-5 space-y-4">
						<Field label="Email">
							<input name="email" type="email" autoComplete="username" required className={inputClass} />
						</Field>
						<Field label="Password">
							<input name="password" type="password" autoComplete="current-password" required className={inputClass} />
						</Field>
					</ActionForm>
				</div>
			</div>
		</main>
	);
}
