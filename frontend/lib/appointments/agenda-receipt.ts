import {
  formatMoneyInput,
  formatOfferingPrice,
  parseMoneyCents,
} from "@/lib/catalog/money";

import type { AgendaPaymentMethod, AgendaReceipt } from "./agenda-api";

// Receipts have their own limit, independent of the catalog price.
export const MAX_CHARGED_AMOUNT_CENTS = 9_999_999;

export const chargedAmountMessage = `Informe um valor de ${formatOfferingPrice(0)} a ${formatOfferingPrice(MAX_CHARGED_AMOUNT_CENTS)}, com até duas casas decimais.`;

export type AgendaReceiptDraft = {
  amount: string;
  payment?: AgendaPaymentMethod;
};

export type AgendaReceiptInput = Pick<
  AgendaReceipt,
  "charged_amount_cents" | "payment_method"
>;

export function toReceiptDraft(
  chargedAmountCents: number,
  payment?: AgendaPaymentMethod,
): AgendaReceiptDraft {
  return { amount: formatMoneyInput(chargedAmountCents), payment };
}

export function parseChargedAmount(amount: string): number | undefined {
  const cents = parseMoneyCents(amount);
  return cents !== undefined && cents <= BigInt(MAX_CHARGED_AMOUNT_CENTS)
    ? Number(cents)
    : undefined;
}

/** Returns undefined until the draft describes a receipt that the API accepts. */
export function parseReceiptDraft(
  draft: AgendaReceiptDraft,
): AgendaReceiptInput | undefined {
  const charged = parseChargedAmount(draft.amount);
  if (charged === undefined) return undefined;
  // A chosen method stays in the draft while the amount is zero, but is never sent.
  if (charged === 0) return { charged_amount_cents: 0 };
  return draft.payment
    ? { charged_amount_cents: charged, payment_method: draft.payment }
    : undefined;
}

/** Omits the amount when it equals the registered price, which the API applies by default. */
export function receiptRequest(
  receipt: AgendaReceiptInput,
  registeredPriceCents: number | undefined,
): Partial<AgendaReceiptInput> {
  const { charged_amount_cents, ...payment } = receipt;
  return charged_amount_cents === registeredPriceCents
    ? payment
    : { charged_amount_cents, ...payment };
}

export function isSameReceipt(
  left: AgendaReceiptInput | undefined,
  right: AgendaReceiptInput | undefined,
): boolean {
  return (
    left !== undefined &&
    right !== undefined &&
    left.charged_amount_cents === right.charged_amount_cents &&
    left.payment_method === right.payment_method
  );
}
