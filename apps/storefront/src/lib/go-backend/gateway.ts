import "server-only";

/**
 * Minimal client for the Stride Go GraphQL gateway (services/graphql).
 * Server-only: the gateway URL and access tokens never reach the browser.
 */

export class GoGatewayError extends Error {
	constructor(
		message: string,
		/** The gateway's `extensions.code`, e.g. NOT_FOUND, FAILED_PRECONDITION. */
		readonly code?: string,
	) {
		super(message);
		this.name = "GoGatewayError";
	}
}

type GatewayBody<T> = {
	data?: T | null;
	errors?: { message?: string; extensions?: { code?: string } }[];
};

export function isGoBackend(): boolean {
	return process.env.COMMERCE_BACKEND === "go";
}

export async function goGraphQL<T>(
	query: string,
	variables: Record<string, unknown> = {},
	accessToken?: string,
): Promise<T> {
	const url = process.env.GO_GATEWAY_URL;
	if (!url) throw new GoGatewayError("Missing GO_GATEWAY_URL env variable", "CONFIG");

	const headers: Record<string, string> = { "Content-Type": "application/json" };
	if (accessToken) headers.Authorization = `Bearer ${accessToken}`;

	const response = await fetch(url, { method: "POST", headers, body: JSON.stringify({ query, variables }) });
	const body = (await response.json().catch(() => ({}))) as GatewayBody<T>;
	const first = body.errors?.[0];
	if (first) throw new GoGatewayError(first.message ?? "Go gateway error", first.extensions?.code);
	if (!response.ok || !body.data) {
		throw new GoGatewayError(`Go gateway returned HTTP ${response.status}`, "HTTP");
	}
	return body.data;
}
