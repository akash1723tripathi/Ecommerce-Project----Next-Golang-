import "server-only";

import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { ACCESS_COOKIE } from "./session";

export class GatewayError extends Error {
	constructor(
		message: string,
		readonly code?: string,
	) {
		super(message);
		this.name = "GatewayError";
	}
}

/** Calls the Go gateway; `token` is sent as a Bearer token. */
export async function gql<T>(query: string, variables: Record<string, unknown> = {}, token?: string): Promise<T> {
	const url = process.env.GO_GATEWAY_URL;
	if (!url) throw new GatewayError("Missing GO_GATEWAY_URL", "CONFIG");
	const res = await fetch(url, {
		method: "POST",
		headers: { "Content-Type": "application/json", ...(token ? { Authorization: `Bearer ${token}` } : {}) },
		body: JSON.stringify({ query, variables }),
		cache: "no-store",
	});
	const body = (await res.json().catch(() => ({}))) as {
		data?: T | null;
		errors?: { message?: string; extensions?: { code?: string } }[];
	};
	const first = body.errors?.[0];
	if (first) throw new GatewayError(first.message ?? "Gateway error", first.extensions?.code);
	if (!res.ok || !body.data) throw new GatewayError(`Gateway returned HTTP ${res.status}`, "HTTP");
	return body.data;
}

/**
 * Runs a query as the signed-in admin. A missing or rejected session sends
 * the browser to the sign-in page (the proxy normally refreshes it first).
 */
export async function adminGql<T>(query: string, variables: Record<string, unknown> = {}): Promise<T> {
	const token = (await cookies()).get(ACCESS_COOKIE)?.value;
	if (!token) redirect("/login");
	try {
		return await gql<T>(query, variables, token);
	} catch (error) {
		if (error instanceof GatewayError && (error.code === "UNAUTHENTICATED" || error.code === "FORBIDDEN")) {
			redirect("/login?error=session");
		}
		throw error;
	}
}

/** Turns a gateway error into a message for the admin, or rethrows. */
export function actionError(error: unknown): string {
	if (error instanceof GatewayError && error.code && !["HTTP", "CONFIG", "INTERNAL_SERVER_ERROR"].includes(error.code)) {
		return error.message;
	}
	console.error("[admin]", error);
	return "Something went wrong. Please try again.";
}
