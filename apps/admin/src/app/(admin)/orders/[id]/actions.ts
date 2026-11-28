"use server";

import { revalidatePath } from "next/cache";
import type { ActionResult } from "@/components/action-form";
import { ORDER_STATUSES, STATUS_LABEL, type OrderStatus } from "@/lib/format";
import { actionError, adminGql } from "@/lib/gateway";

export async function updateStatus(_prev: ActionResult, form: FormData): Promise<ActionResult> {
	const id = String(form.get("id") ?? "");
	const status = String(form.get("status") ?? "") as OrderStatus;
	if (!id || !ORDER_STATUSES.includes(status)) return { ok: false, message: "Unknown status." };
	try {
		await adminGql(`mutation($id: String!, $s: OrderStatus!) { updateOrderStatus(id: $id, status: $s) { id } }`, { id, s: status });
	} catch (error) {
		return { ok: false, message: actionError(error) };
	}
	revalidatePath(`/orders/${id}`);
	revalidatePath("/orders");
	return { ok: true, message: `Marked as ${STATUS_LABEL[status].toLowerCase()}.` };
}
