"use client";

import { useActionState, type ReactNode } from "react";
import { useFormStatus } from "react-dom";

export type ActionResult = { ok: boolean; message?: string } | null;
export type FormAction = (prev: ActionResult, formData: FormData) => Promise<ActionResult>;

function SubmitButton({ label, variant }: { label: string; variant: "primary" | "secondary" | "danger" }) {
	const { pending } = useFormStatus();
	const style =
		variant === "primary"
			? "bg-neutral-900 text-white hover:bg-neutral-700"
			: variant === "danger"
				? "bg-white text-red-700 ring-1 ring-inset ring-red-200 hover:bg-red-50"
				: "bg-white text-neutral-900 ring-1 ring-inset ring-neutral-300 hover:bg-neutral-50";
	return (
		<button
			type="submit"
			disabled={pending}
			className={`inline-flex items-center rounded-lg px-3.5 py-2 text-sm font-medium disabled:opacity-50 ${style}`}
		>
			{pending ? "Saving…" : label}
		</button>
	);
}

/** A form bound to a server action that shows the action's result inline. */
export function ActionForm({
	action,
	submitLabel,
	variant = "primary",
	children,
	className = "",
	confirm,
}: {
	action: FormAction;
	submitLabel: string;
	variant?: "primary" | "secondary" | "danger";
	children?: ReactNode;
	className?: string;
	/** Ask before submitting (for irreversible actions). */
	confirm?: string;
}) {
	const [state, formAction] = useActionState(action, null);
	return (
		<form
			action={formAction}
			className={className}
			onSubmit={(e) => {
				if (confirm && !window.confirm(confirm)) e.preventDefault();
			}}
		>
			{children}
			<div className="mt-3 flex flex-wrap items-center gap-3">
				<SubmitButton label={submitLabel} variant={variant} />
				{state?.message ? (
					<p role="status" className={`text-sm ${state.ok ? "text-emerald-700" : "text-red-700"}`}>
						{state.message}
					</p>
				) : null}
			</div>
		</form>
	);
}
