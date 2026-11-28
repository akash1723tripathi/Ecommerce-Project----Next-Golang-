"use server";

import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import type { ActionResult } from "@/components/action-form";
import { GatewayError, gql } from "@/lib/gateway";
import { REFRESH_COOKIE, SESSION_FIELDS, clearSession, writeSession, type GoSession } from "@/lib/session";

export async function signIn(_prev: ActionResult, form: FormData): Promise<ActionResult> {
	const email = String(form.get("email") ?? "").trim();
	const password = String(form.get("password") ?? "");
	if (!email || !password) return { ok: false, message: "Enter your email and password." };

	let session: GoSession;
	try {
		session = (
			await gql<{ login: GoSession }>(`mutation($i: LoginInput!) { login(input: $i) { ${SESSION_FIELDS} } }`, {
				i: { email, password },
			})
		).login;
	} catch (error) {
		if (error instanceof GatewayError && error.code === "UNAUTHENTICATED") {
			return { ok: false, message: "Wrong email or password." };
		}
		console.error("[admin] sign-in", error);
		return { ok: false, message: "Could not reach the store backend. Please try again." };
	}

	if (session.account.role !== "ADMIN") {
		// Not an admin: end the session we just started and say so plainly.
		await gql(`mutation($t: String!) { logout(refreshToken: $t) }`, { t: session.refreshToken }).catch(() => undefined);
		return { ok: false, message: "This account doesn't have admin access." };
	}
	writeSession(await cookies(), session);
	redirect("/");
}

export async function signOut(): Promise<void> {
	const store = await cookies();
	const refresh = store.get(REFRESH_COOKIE)?.value;
	if (refresh) await gql(`mutation($t: String!) { logout(refreshToken: $t) }`, { t: refresh }).catch(() => undefined);
	clearSession(store);
	redirect("/login");
}
