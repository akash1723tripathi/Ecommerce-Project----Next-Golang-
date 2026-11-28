/**
 * Admin session cookies (httpOnly, scoped to /admin). Edge-safe: the proxy
 * imports this, so no Node APIs.
 */

export const ACCESS_COOKIE = "stride_admin_access";
export const REFRESH_COOKIE = "stride_admin_refresh";

export type GoSession = {
	accessToken: string;
	accessTokenExpiresAt: string;
	refreshToken: string;
	refreshTokenExpiresAt: string;
	account: { id: string; name: string; email: string; role: "ADMIN" | "CUSTOMER" };
};

export const SESSION_FIELDS =
	"accessToken accessTokenExpiresAt refreshToken refreshTokenExpiresAt account { id name email role }";

type CookieWriter = {
	set: (name: string, value: string, options: Record<string, unknown>) => unknown;
};

const maxAge = (iso: string) => Math.max(0, Math.floor((Date.parse(iso) - Date.now()) / 1000));

export function writeSession(store: CookieWriter, s: GoSession): void {
	const base = { httpOnly: true, sameSite: "strict", secure: process.env.NODE_ENV === "production", path: "/admin" };
	store.set(ACCESS_COOKIE, s.accessToken, { ...base, maxAge: maxAge(s.accessTokenExpiresAt) });
	store.set(REFRESH_COOKIE, s.refreshToken, { ...base, maxAge: maxAge(s.refreshTokenExpiresAt) });
}

/** Expires both cookies on the same path they were set on. */
export function clearSession(store: CookieWriter): void {
	const gone = { httpOnly: true, sameSite: "strict", secure: process.env.NODE_ENV === "production", path: "/admin", maxAge: 0 };
	store.set(ACCESS_COOKIE, "", gone);
	store.set(REFRESH_COOKIE, "", gone);
}

/** Reads `exp` without verifying (the gateway verifies every request). */
export function expiresAtMs(token: string): number | null {
	const payload = token.split(".")[1];
	if (!payload) return null;
	try {
		const json = atob(payload.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(payload.length / 4) * 4, "="));
		const exp = (JSON.parse(json) as { exp?: unknown }).exp;
		return typeof exp === "number" ? exp * 1000 : null;
	} catch {
		return null;
	}
}

export function needsRefresh(accessToken: string | undefined): boolean {
	if (!accessToken) return true;
	const exp = expiresAtMs(accessToken);
	return exp === null || exp - Date.now() < 60_000;
}

/** Exchange a refresh token; `signedOut` means the cookies should be cleared. */
export async function refreshSession(
	refreshToken: string,
): Promise<{ ok: true; session: GoSession } | { ok: false; signedOut: boolean }> {
	const url = process.env.GO_GATEWAY_URL;
	if (!url) return { ok: false, signedOut: false };
	try {
		const res = await fetch(url, {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({
				query: `mutation($t: String!) { refreshToken(refreshToken: $t) { ${SESSION_FIELDS} } }`,
				variables: { t: refreshToken },
			}),
		});
		const body = (await res.json()) as {
			data?: { refreshToken?: GoSession | null } | null;
			errors?: { extensions?: { code?: string } }[];
		};
		const session = body.data?.refreshToken;
		// A demoted account loses admin access at the next refresh.
		if (session && session.account.role === "ADMIN") return { ok: true, session };
		if (session) return { ok: false, signedOut: true };
		const code = body.errors?.[0]?.extensions?.code;
		return { ok: false, signedOut: code === "UNAUTHENTICATED" || code === "BAD_USER_INPUT" };
	} catch {
		return { ok: false, signedOut: false };
	}
}
