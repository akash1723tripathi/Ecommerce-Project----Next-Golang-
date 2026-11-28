import { beforeEach, describe, expect, it, vi } from "vitest";

/**
 * The checkout handlers translate Saleor's payment protocol onto Go. These
 * tests stub the Go gateway and check each decision the checkout app relies on.
 */

const state = vi.hoisted(() => ({
	token: "access-token" as string | undefined,
	orderStatus: "PAID" as string,
	cart: null as Record<string, unknown> | null,
	calls: [] as string[],
}));

vi.mock("../auth", () => ({ currentAccessToken: async () => state.token }));

vi.mock("../gateway", async () => {
	const actual = await vi.importActual<typeof import("../gateway")>("../gateway");
	return {
		...actual,
		goGraphQL: async (query: string, variables: Record<string, unknown> = {}) => {
			const op = /\{\s*(\w+)/.exec(query.replace(/^\s*(query|mutation)(\([^)]*\))?/, ""))?.[1] ?? "?";
			state.calls.push(op);
			switch (op) {
				case "cart":
					return { cart: state.cart };
				case "cartDelete":
					return { cartDelete: true };
				case "checkout":
					return { checkout: { id: "order-1" } };
				case "payOrder":
					return { payOrder: { clientSecret: "pi_123_secret_abc" } };
				case "order":
					return { order: { status: state.orderStatus } };
				case "me":
					return { me: { id: "acct-1", email: "shopper@example.com" } };
				case "paymentConfig":
					return { paymentConfig: { publishableKey: "pk_test_123" } };
				case "cartSetEmail":
					return { cartSetEmail: { ...state.cart, email: variables.e } };
				default:
					throw new Error(`unexpected gateway call ${op}`);
			}
		},
	};
});

const { checkoutOperations: ops } = await import("./checkout");

function goCart(overrides: Record<string, unknown> = {}) {
	return {
		id: "cart-1",
		totalQuantity: 1,
		subtotal: 65,
		subtotalCents: 6500,
		currency: "USD",
		checkoutReady: true,
		email: "shopper@example.com",
		shippingAddress: null,
		billingAddress: null,
		deliveryMethod: { id: "standard", name: "Standard", priceCents: 500, minDays: 3, maxDays: 5 },
		shippingOptions: [],
		shippingCents: 500,
		totalCents: 7000,
		orderId: "order-1",
		lines: [
			{
				sku: "CITY-LOOP-9.0",
				quantity: 2,
				size: 9,
				unitPriceCents: 3250,
				totalCents: 6500,
				stock: 1,
				available: false,
				product: { id: "p1", slug: "city-loop", name: "City Loop", category: "lifestyle", price: 32.5, currency: "USD", images: [] },
			},
		],
		...overrides,
	};
}

beforeEach(() => {
	state.token = "access-token";
	state.orderStatus = "PAID";
	state.cart = goCart();
	state.calls = [];
});

describe("Go checkout adapter", () => {
	it("asks guests to sign in before paying, without placing an order", async () => {
		state.token = undefined;
		const { transactionInitialize } = await ops.transactionInitialize({ checkoutId: "cart-1" } as never);
		expect(transactionInitialize.transactionEvent.type).toBe("CHARGE_FAILURE");
		expect(transactionInitialize.errors[0]?.message).toMatch(/sign in/i);
		expect(state.calls).not.toContain("checkout");
	});

	it("places the order and returns the Stripe client secret", async () => {
		const { transactionInitialize } = await ops.transactionInitialize({ checkoutId: "cart-1" } as never);
		expect(state.calls).toEqual(["checkout", "payOrder"]);
		expect(transactionInitialize.transaction?.id).toBe("order-1");
		expect(transactionInitialize.data).toEqual({ paymentIntent: { stripeClientSecret: "pi_123_secret_abc" } });
		expect(transactionInitialize.errors).toEqual([]);
	});

	it("reports the payment from the order status after Stripe confirms", async () => {
		state.orderStatus = "PAID";
		expect((await ops.transactionProcess({ id: "order-1" } as never)).transactionProcess.transactionEvent.type).toBe(
			"CHARGE_SUCCESS",
		);
		state.orderStatus = "CANCELLED";
		expect((await ops.transactionProcess({ id: "order-1" } as never)).transactionProcess.transactionEvent.type).toBe(
			"CHARGE_FAILURE",
		);
	});

	it("completes a paid checkout: returns the order and clears the bag", async () => {
		const { checkoutComplete } = await ops.checkoutComplete({ checkoutId: "cart-1" } as never);
		expect(checkoutComplete.errors).toEqual([]);
		expect(checkoutComplete.order).toMatchObject({ id: "order-1", total: { gross: { amount: 70, currency: "USD" } } });
		expect(state.calls).toContain("cartDelete");
	});

	it("refuses to complete a checkout that has no order", async () => {
		state.cart = goCart({ orderId: null });
		const { checkoutComplete } = await ops.checkoutComplete({ checkoutId: "cart-1" } as never);
		expect(checkoutComplete.order).toBeNull();
		expect(checkoutComplete.errors[0]?.code).toBe("CHECKOUT_NOT_FULLY_PAID");
		expect(state.calls).not.toContain("cartDelete");
	});

	it("does not complete a cancelled order", async () => {
		state.orderStatus = "CANCELLED";
		const { checkoutComplete } = await ops.checkoutComplete({ checkoutId: "cart-1" } as never);
		expect(checkoutComplete.order).toBeNull();
		expect(state.calls).not.toContain("cartDelete");
	});

	it("hands Stripe.js only the publishable key", async () => {
		const { paymentGatewayInitialize } = await ops.paymentGatewaysInitialize();
		expect(paymentGatewayInitialize.gatewayConfigs).toEqual([
			{ id: "saleor.app.payment.stripe", data: { stripePublishableKey: "pk_test_123" }, errors: [] },
		]);
	});

	it("maps the cart to Saleor's checkout: totals, delivery, stock problems", async () => {
		const { checkout } = await ops.checkout({ id: "cart-1" } as never);
		expect(checkout).toMatchObject({
			id: "cart-1",
			totalPrice: { gross: { amount: 70 } },
			shippingPrice: { gross: { amount: 5 } },
			subtotalPrice: { gross: { amount: 65 } },
			delivery: { id: "standard" },
			chargeStatus: "FULL",
			problems: [{ __typename: "CheckoutLineProblemInsufficientStock", availableQuantity: 1, line: { id: "CITY-LOOP-9.0" } }],
		});
	});

	it("fills a signed-in shopper's email like Saleor does", async () => {
		state.cart = goCart({ email: null, orderId: null });
		const { checkout } = await ops.checkout({ id: "cart-1" } as never);
		expect(checkout?.email).toBe("shopper@example.com");
		expect(state.calls).toContain("cartSetEmail");
	});
});
