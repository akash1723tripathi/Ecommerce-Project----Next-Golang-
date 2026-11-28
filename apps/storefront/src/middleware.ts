import { type NextRequest, NextResponse } from "next/server";
import { DefaultChannelSlug } from "@/app/config";
import { getStaticStorefrontChannelSlugs, isAllowedStorefrontChannel } from "@/config/channels";
import { getDefaultLocaleSlug, isLocaleSlug, isStorefrontLocaleSlug } from "@/config/locale";
import { BROWSE_LOCALE_COOKIE, getBrowseLocaleCookieOptions } from "@/lib/browse-locale";
import { isGoBackend } from "@/lib/go-backend/gateway";
import {
	clearSessionCookies,
	goAuthCookieNames,
	needsRefresh,
	refreshGoSession,
	writeSessionCookies,
	type GoSession,
} from "@/lib/go-backend/session";
import { buildStorefrontPath } from "@/lib/storefront-path";

const RESERVED_ROOT_SEGMENTS = new Set([
	"admin", // Stride: the admin zone (apps/admin), forwarded by a rewrite
	"api",
	"checkout",
	"order",
	"_next",
	"favicon.ico",
	"robots.txt",
	"sitemap.xml",
]);

function isChannelSlug(segment: string): boolean {
	const allowed = getStaticStorefrontChannelSlugs();
	return isAllowedStorefrontChannel(segment, allowed);
}

function withBrowseLocaleCookie(request: NextRequest, response: NextResponse, locale: string): NextResponse {
	if (!isStorefrontLocaleSlug(locale)) {
		return response;
	}

	// Skip Set-Cookie when the value is already correct — re-setting on every HTML response
	// marks responses as uncacheable at shared CDNs even when nothing changed.
	const current = request.cookies.get(BROWSE_LOCALE_COOKIE)?.value;
	if (current === locale) {
		return response;
	}

	response.cookies.set(BROWSE_LOCALE_COOKIE, locale, getBrowseLocaleCookieOptions());
	return response;
}

function route(request: NextRequest): NextResponse {
	const { pathname } = request.nextUrl;

	if (
		pathname.startsWith("/_next") ||
		pathname.startsWith("/api") ||
		pathname.includes(".") // static files
	) {
		return NextResponse.next();
	}

	const segments = pathname.split("/").filter(Boolean);
	const defaultLocale = getDefaultLocaleSlug();
	const defaultChannel = DefaultChannelSlug ?? getStaticStorefrontChannelSlugs()[0];

	// Root → default browse home
	if (segments.length === 0) {
		if (!defaultChannel) {
			return NextResponse.next();
		}
		const url = request.nextUrl.clone();
		url.pathname = buildStorefrontPath(defaultLocale, defaultChannel);
		return withBrowseLocaleCookie(request, NextResponse.redirect(url, 308), defaultLocale);
	}

	const [first, second, ...rest] = segments;

	if (RESERVED_ROOT_SEGMENTS.has(first)) {
		return NextResponse.next();
	}

	// Disabled locale slug (defined but not in NEXT_PUBLIC_STOREFRONT_LOCALES) → canonical default locale
	if (isLocaleSlug(first) && !isStorefrontLocaleSlug(first)) {
		if (second && isChannelSlug(second)) {
			const url = request.nextUrl.clone();
			const suffix = rest.length > 0 ? `/${rest.join("/")}` : "";
			url.pathname = buildStorefrontPath(defaultLocale, second, suffix);
			return withBrowseLocaleCookie(request, NextResponse.redirect(url, 308), defaultLocale);
		}
		return NextResponse.next();
	}

	// Canonical format: /{locale}/{channel}/…
	if (isStorefrontLocaleSlug(first)) {
		if (second && isChannelSlug(second)) {
			return withBrowseLocaleCookie(request, NextResponse.next(), first);
		}

		// /{locale} only → add default channel
		if (!second && defaultChannel) {
			const url = request.nextUrl.clone();
			url.pathname = buildStorefrontPath(first, defaultChannel);
			return withBrowseLocaleCookie(request, NextResponse.redirect(url, 308), first);
		}

		return NextResponse.next();
	}

	// Legacy: /{channel}/… → /{defaultLocale}/{channel}/…
	if (isChannelSlug(first)) {
		const url = request.nextUrl.clone();
		const suffix = [second, ...rest].filter(Boolean).join("/");
		url.pathname = buildStorefrontPath(defaultLocale, first, suffix ? `/${suffix}` : "");
		return withBrowseLocaleCookie(request, NextResponse.redirect(url, 308), defaultLocale);
	}

	return NextResponse.next();
}

type SessionChange = { kind: "refreshed"; session: GoSession } | { kind: "signed-out" } | null;

/**
 * Stride (Go backend): keep the session fresh before anything renders. Pages
 * cannot write cookies while rendering, so the access token is refreshed here,
 * where the response can carry the new cookies and the request can be updated
 * so this very render already sees the new token.
 */
async function refreshGoSessionIfNeeded(request: NextRequest): Promise<SessionChange> {
	if (!isGoBackend()) return null;
	const names = goAuthCookieNames();
	const refreshToken = request.cookies.get(names.refresh)?.value;
	if (!refreshToken || !needsRefresh(request.cookies.get(names.access)?.value)) return null;

	const result = await refreshGoSession(decodeURIComponent(refreshToken));
	if (result.ok) {
		request.cookies.set(names.access, result.session.accessToken);
		request.cookies.set(names.refresh, result.session.refreshToken);
		return { kind: "refreshed", session: result.session };
	}
	if (result.signedOut) {
		request.cookies.delete(names.access);
		request.cookies.delete(names.refresh);
		return { kind: "signed-out" };
	}
	return null;
}

export async function middleware(request: NextRequest) {
	const change = await refreshGoSessionIfNeeded(request);
	const routed = route(request);
	if (!change) return routed;

	// Forward the updated cookies to this request's render (only for pass-through responses).
	const response =
		routed.headers.get("x-middleware-next") === "1"
			? NextResponse.next({ request: { headers: request.headers } })
			: routed;
	routed.cookies.getAll().forEach((cookie) => response.cookies.set(cookie));
	if (change.kind === "refreshed") writeSessionCookies(response.cookies, change.session);
	else clearSessionCookies(response.cookies);
	return response;
}

export const config = {
	/**
	 * Vercel bills an Edge Middleware invocation for every matched request, including the
	 * ones this function immediately no-ops on. Excluding them here means they are never
	 * invoked at all: API routes, the checkout surface, all `_next` internals, and any
	 * path ending in a file extension (public/ assets, fonts, icons — this also covers
	 * favicon.ico, robots.txt and sitemap.xml).
	 *
	 * Prefixes are anchored with `/` or `$` so they exclude `/api/…` without also
	 * excluding a channel or locale slug that merely starts with those letters.
	 *
	 * The equivalent guards at the top of `middleware()` stay as a backstop for runtimes
	 * that apply the matcher differently (self-hosted, `next start`).
	 */
	// Stride: checkout and order pages are matched too, so the Go session is refreshed there.
	matcher: ["/((?!api/|api$|_next/|.*\\.[\\w]+$).*)"],
};
