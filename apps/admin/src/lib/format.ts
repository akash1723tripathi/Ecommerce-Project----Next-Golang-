export type OrderStatus = "PENDING" | "PAID" | "SHIPPED" | "DELIVERED" | "CANCELLED";

export const ORDER_STATUSES: OrderStatus[] = ["PENDING", "PAID", "SHIPPED", "DELIVERED", "CANCELLED"];

export const STATUS_LABEL: Record<OrderStatus, string> = {
	PENDING: "Awaiting payment",
	PAID: "Paid",
	SHIPPED: "Shipped",
	DELIVERED: "Delivered",
	CANCELLED: "Cancelled",
};

export function money(cents: number, currency = "USD"): string {
	return new Intl.NumberFormat("en-US", { style: "currency", currency }).format(cents / 100);
}

export function date(iso: string): string {
	return new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeStyle: "short" }).format(new Date(iso));
}

export function shortId(id: string): string {
	return id.slice(-8).toUpperCase();
}

export function sizeLabel(size: number): string {
	return Number.isInteger(size) ? String(size) : size.toFixed(1);
}
