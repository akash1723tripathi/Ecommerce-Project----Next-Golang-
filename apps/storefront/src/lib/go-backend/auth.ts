import "server-only";

import { cookies } from "next/headers";
import type { AuthApiError } from "@/lib/auth/auth-api-types";
import { goGraphQL, GoGatewayError } from "./gateway";
import { clearSessionCookies, goAuthCookieNames, GO_SESSION_FIELDS, writeSessionCookies, type GoSession } from "./session";

/**
 * Sign-in, sign-up and sign-out against the Go account service. Called from
 * route handlers and server actions, where cookies can be written.
 */

function authErrors(error: unknown, fallback: string): AuthApiError[] {
	if (!(error instanceof GoGatewayError)) return [{ message: fallback }];
	switch (error.code) {
		case "UNAUTHENTICATED":
			return [{ message: "Invalid email or password", code: "INVALID_CREDENTIALS" }];
		case "CONFLICT":
			return [{ message: error.message, code: "UNIQUE" }];
		case "BAD_USER_INPUT":
			return [{ message: error.message, code: "INVALID" }];
		default:
			return [{ message: fallback }];
	}
}

export async function goSignIn(
	email: string,
	password: string,
): Promise<{ ok: true } | { ok: false; errors: AuthApiError[] }> {
	try {
		const data = await goGraphQL<{ login: GoSession }>(
			`mutation($i: LoginInput!) { login(input: $i) { ${GO_SESSION_FIELDS} } }`,
			{ i: { email, password } },
		);
		writeSessionCookies(await cookies(), data.login);
		return { ok: true };
	} catch (error) {
		return { ok: false, errors: authErrors(error, "Sign in failed") };
	}
}

/** Creates the account. The shopper signs in next (the Go service needs no email confirmation). */
export async function goRegister(input: {
	firstName?: string;
	lastName?: string;
	email: string;
	password: string;
}): Promise<{ ok: true; user: { id: string; email: string } } | { ok: false; errors: AuthApiError[] }> {
	const name = [input.firstName, input.lastName].filter(Boolean).join(" ").trim() || input.email.split("@")[0]!;
	try {
		const data = await goGraphQL<{ register: { account: { id: string; email: string }; refreshToken: string } }>(
			`mutation($i: RegisterInput!) { register(input: $i) { account { id email } refreshToken } }`,
			{ i: { name, email: input.email, password: input.password } },
		);
		// Go starts a session on register; the storefront signs in separately,
		// so end this one instead of leaving an unused token valid for 30 days.
		await goGraphQL(`mutation($t: String!) { logout(refreshToken: $t) }`, { t: data.register.refreshToken }).catch(
			() => undefined,
		);
		return { ok: true, user: data.register.account };
	} catch (error) {
		return { ok: false, errors: authErrors(error, "Could not create the account") };
	}
}

/** Revokes the refresh token in Go (best effort) and clears the cookies. */
export async function goSignOut(): Promise<void> {
	const store = await cookies();
	const refreshToken = store.get(goAuthCookieNames().refresh)?.value;
	if (refreshToken) {
		await goGraphQL(`mutation($t: String!) { logout(refreshToken: $t) }`, { t: decodeURIComponent(refreshToken) }).catch(
			() => undefined,
		);
	}
	clearSessionCookies(store);
}

/** The current access token, if any. The middleware keeps it fresh. */
export async function currentAccessToken(): Promise<string | undefined> {
	const value = (await cookies()).get(goAuthCookieNames().access)?.value;
	return value ? decodeURIComponent(value) : undefined;
}
