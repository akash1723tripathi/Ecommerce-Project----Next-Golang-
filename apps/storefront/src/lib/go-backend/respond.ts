import "server-only";

import { GoGatewayError } from "./gateway";
import { accountOperations } from "./operations/account";
import { cartOperations } from "./operations/cart";
import { catalogOperations } from "./operations/catalog";
import { checkoutOperations } from "./operations/checkout";

/**
 * Saleor -> Go adapter.
 *
 * With COMMERCE_BACKEND=go, the Saleor GraphQL client hands each operation to
 * `goResponse` instead of calling Saleor. Each handler answers one Saleor
 * operation (by name) from the Go gateway and returns data in the exact shape
 * of Saleor's generated types. The result is wrapped in a normal JSON
 * `Response`, so caching, error handling and every caller above the client
 * keep working unchanged.
 */

type Handler = (variables: never) => Promise<unknown>;

const operations: Record<string, Handler> = {
	...catalogOperations,
	...cartOperations,
	...accountOperations,
	...checkoutOperations,
};

const warned = new Set<string>();

function json(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

export function supportsOperation(name: string): boolean {
	return name in operations;
}

export async function goResponse(operationName: string, requestBody?: string): Promise<Response> {
	const handler = operations[operationName];
	if (!handler) {
		if (!warned.has(operationName)) {
			warned.add(operationName);
			console.warn(`[go-backend] ${operationName} is not implemented for the Go backend yet`);
		}
		return json({
			data: null,
			errors: [{ message: `${operationName} is not available`, extensions: { code: "NOT_IMPLEMENTED" } }],
		});
	}

	let variables: Record<string, unknown> = {};
	try {
		variables = requestBody ? ((JSON.parse(requestBody) as { variables?: Record<string, unknown> }).variables ?? {}) : {};
	} catch {
		// Leave variables empty; handlers treat missing input as "no filter".
	}

	try {
		const data = await handler(variables as never);
		return json({ data });
	} catch (error) {
		if (error instanceof GoGatewayError && error.code === "CONFIG") throw error;
		const message = error instanceof Error ? error.message : String(error);
		const code = error instanceof GoGatewayError ? error.code : undefined;
		console.error(`[go-backend] ${operationName} failed: ${message}`);
		// Transport-level failures become 503 so the Saleor client's retry logic applies.
		if (error instanceof GoGatewayError && (code === "HTTP" || code === "SERVICE_UNAVAILABLE")) {
			return json({ errors: [{ message }] }, 503);
		}
		if (!(error instanceof GoGatewayError)) return json({ errors: [{ message }] }, 503);
		return json({ data: null, errors: [{ message, extensions: { code } }] });
	}
}
