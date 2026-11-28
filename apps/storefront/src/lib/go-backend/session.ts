/**
 * Go auth session cookies.
 *
 * Go tokens are stored under the same cookie names `@saleor/auth-sdk` uses, so
 * every existing "is someone signed in?" check in the storefront keeps
 * working unchanged. Both cookies are httpOnly: the browser never reads them.
 *
 * Edge-safe (used by middleware): no Node APIs.
 */
import { encodeCookieName } from "@/lib/auth/constants";

export type GoSession = {
	accessToken: string;
	accessTokenExpiresAt: string;
	refreshToken: string;
	refreshTokenExpiresAt: string;
};

type CookieWriter = {
	set: (name: string, value: string, options: Record<string, unknown>) => unknown;
	delete: (name: string) => unknown;
};

/** Saleor's storage keys are "<api url>+<marker>"; the API URL is only a namespace here. */
function storageNamespace(): string {
	return process.env.NEXT_PUBLIC_SALEOR_API_URL || "stride-go";
}

export function goAuthCookieNames() {
	const ns = storageNamespace();
	return {
		access: encodeCookieName(`${ns}+saleor_auth_access_token`),
		refresh: encodeCookieName(`${ns}+saleor_auth_module_refresh_token`),
	};
}

function maxAgeSeconds(expiresAt: string): number {
	return Math.max(0, Math.floor((Date.parse(expiresAt) - Date.now()) / 1000));
}

export function writeSessionCookies(store: CookieWriter, session: GoSession): void {
	const names = goAuthCookieNames();
	const base = { httpOnly: true, sameSite: "lax", secure: process.env.NODE_ENV === "production", path: "/" };
	store.set(names.access, session.accessToken, { ...base, maxAge: maxAgeSeconds(session.accessTokenExpiresAt) });
	store.set(names.refresh, session.refreshToken, { ...base, maxAge: maxAgeSeconds(session.refreshTokenExpiresAt) });
}

export function clearSessionCookies(store: CookieWriter): void {
	const names = goAuthCookieNames();
	store.delete(names.access);
	store.delete(names.refresh);
}

/** Reads `exp` from a JWT without verifying it (the Go gateway verifies). */
export function jwtExpiresAtMs(token: string): number | null {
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

/** Refresh a little early so a page render never starts with a token about to expire. */
export const REFRESH_LEEWAY_MS = 60_000;

export function needsRefresh(accessToken: string | undefined, now = Date.now()): boolean {
	if (!accessToken) return true;
	const exp = jwtExpiresAtMs(accessToken);
	return exp === null || exp - now < REFRESH_LEEWAY_MS;
}

const SESSION_FIELDS = "accessToken accessTokenExpiresAt refreshToken refreshTokenExpiresAt";

type RefreshResult = { ok: true; session: GoSession } | { ok: false; signedOut: boolean };

/**
 * Exchanges a refresh token for a new pair. `signedOut` is true when the
 * gateway rejected the token (expired, revoked, reused): the cookies should be
 * cleared. Network failures keep the cookies so a later request can retry.
 */
export async function refreshGoSession(refreshToken: string): Promise<RefreshResult> {
	const url = process.env.GO_GATEWAY_URL;
	if (!url) return { ok: false, signedOut: false };
	try {
		const response = await fetch(url, {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({
				query: `mutation($t: String!) { refreshToken(refreshToken: $t) { ${SESSION_FIELDS} } }`,
				variables: { t: refreshToken },
			}),
		});
		const body = (await response.json()) as {
			data?: { refreshToken?: GoSession | null } | null;
			errors?: { extensions?: { code?: string } }[];
		};
		const session = body.data?.refreshToken;
		if (session) return { ok: true, session };
		const code = body.errors?.[0]?.extensions?.code;
		return { ok: false, signedOut: code === "UNAUTHENTICATED" || code === "BAD_USER_INPUT" };
	} catch {
		return { ok: false, signedOut: false };
	}
}

export const GO_SESSION_FIELDS = SESSION_FIELDS;
