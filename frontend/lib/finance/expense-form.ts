import { formatMoneyInput, parseMoneyCents } from "@/lib/catalog/money";
import { isBookingDate } from "@/lib/establishment/public-booking";

import type { Expense } from "./expenses";

/** Mirror the backend limits. The description is counted in code points. */
export const MAX_DESCRIPTION_LENGTH = 120;
export const MAX_AMOUNT_CENTS = 999_999_999;

export type ExpenseDraft = {
  description: string;
  categoryId: string;
  amount: string;
  paid: boolean;
  paidDate: string;
  plannedDate?: string; // Undefined until edited, so it follows the date of a payment.
};

/** Named after the API fields, so a refusal finds its place in the form. */
export const expenseFormFields = [
  "description",
  "category_id",
  "amount_cents",
  "planned_date",
  "paid_date",
] as const;

export type ExpenseFormErrors = Partial<
  Record<(typeof expenseFormFields)[number], string>
>;

export type ExpenseValues = {
  description: string;
  category_id: string;
  amount_cents: number;
  planned_date: string;
  paid_date?: string;
};

export const expenseFormMessages = {
  description: `Informe uma descrição com até ${MAX_DESCRIPTION_LENGTH} caracteres.`,
  category: "Escolha uma categoria ativa.",
  amount: "Informe um valor de R$ 0,01 a R$ 9.999.999,99.",
  plannedDate: "Informe uma data prevista válida.",
  paidDate: "Informe uma data de pagamento válida.",
};

export function newExpenseDraft(today: string): ExpenseDraft {
  return {
    description: "",
    categoryId: "",
    amount: "",
    paid: false,
    paidDate: today,
  };
}

export function draftFromExpense(expense: Expense): ExpenseDraft {
  return {
    description: expense.description,
    categoryId: expense.category.id,
    amount: formatMoneyInput(expense.amount_cents),
    paid: expense.status === "paid",
    paidDate: expense.paid_date ?? "",
    plannedDate: expense.planned_date,
  };
}

export function plannedDateOf(draft: ExpenseDraft) {
  return draft.plannedDate ?? (draft.paid ? draft.paidDate : "");
}

/**
 * Checks only what does not depend on the current day, which may change while the form is open.
 * The backend refuses past and future dates.
 */
export function parseExpenseDraft(
  draft: ExpenseDraft,
): { values: ExpenseValues } | { errors: ExpenseFormErrors } {
  const errors: ExpenseFormErrors = {};
  const description = draft.description.trim();
  if (description === "" || [...description].length > MAX_DESCRIPTION_LENGTH)
    errors.description = expenseFormMessages.description;
  if (draft.categoryId === "")
    errors.category_id = expenseFormMessages.category;
  const cents = parseMoneyCents(draft.amount);
  if (cents === undefined || cents < 1n || cents > BigInt(MAX_AMOUNT_CENTS))
    errors.amount_cents = expenseFormMessages.amount;
  if (draft.paid && !isBookingDate(draft.paidDate))
    errors.paid_date = expenseFormMessages.paidDate;
  const plannedDate = plannedDateOf(draft);
  if (!isBookingDate(plannedDate))
    errors.planned_date = expenseFormMessages.plannedDate;
  if (Object.keys(errors).length > 0) return { errors };
  return {
    values: {
      description,
      category_id: draft.categoryId,
      amount_cents: Number(cents),
      planned_date: plannedDate,
      ...(draft.paid ? { paid_date: draft.paidDate } : {}),
    },
  };
}
