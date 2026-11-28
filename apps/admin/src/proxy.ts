import { NextResponse, type NextRequest } from "next/server";
import { ACCESS_COOKIE, REFRESH_COOKIE, clearSession, needsRefresh, refreshSession, writeSession } from "@/lib/session";

/**
 * Guards every admin page. Before a page renders (pages cannot set cookies
 * while rendering), an expiring access token is refreshed here and the new
 * cookies are passed both to the browser and to this request.
 */
export async function proxy(request: NextRequest) {
	const isLogin = request.nextUrl.pathname === "/login";
	const access = request.cookies.get(ACCESS_COOKIE)?.value;
	const refresh = request.cookies.get(REFRESH_COOKIE)?.value;

	if (refresh && needsRefresh(access)) {
		const result = await refreshSession(refresh);
		if (result.ok) {
			request.cookies.set(ACCESS_COOKIE, result.session.accessToken);
			request.cookies.set(REFRESH_COOKIE, result.session.refreshToken);
			const response = NextResponse.next({ request: { headers: request.headers } });
			writeSession(response.cookies, result.session);
			return response;
		}
		if (result.signedOut) {
			const url = request.nextUrl.clone();
			url.pathname = "/login";
			url.search = "";
			const response = isLogin ? NextResponse.next() : NextResponse.redirect(url);
			clearSession(response.cookies);
			return response;
		}
	}

	if (!access && !refresh && !isLogin) {
		const url = request.nextUrl.clone();
		url.pathname = "/login";
		url.search = "";
		return NextResponse.redirect(url);
	}
	return NextResponse.next();
}

export const config = {
	// Everything except Next internals and files with an extension.
	matcher: ["/((?!_next/|.*\\.[\\w]+$).*)"],
};
