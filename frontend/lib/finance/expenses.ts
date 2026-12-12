import { apiFetch, type ApiFetchOptions } from "@/lib/api/client";
import { DEFAULT_PAGE_SIZE } from "@/lib/api/pagination";
import { isAgendaTimeZone } from "@/lib/appointments/agenda-display";
import {
  isBookingDate,
  isBookingInstant,
  isRecord,
} from "@/lib/establishment/public-booking";
import type { components } from "@/types/generated/api";

import { isEffectivePeriod, type FinancialPeriod } from "./period";

export type ExpensesPage = components["schemas"]["ExpensesResponse"];
export type Expense = components["schemas"]["Expense"];
export type ExpenseStatus = components["schemas"]["ExpenseStatus"];
export type ExpenseCategory = components["schemas"]["ExpenseCategory"];
export type ExpenseConfirmation = components["schemas"]["ExpenseConfirmation"];
export type ExpenseCategoriesResponse =
  components["schemas"]["ExpenseCategoriesResponse"];
export type ExpensesQuery = {
  status: ExpenseStatus;
  period?: FinancialPeriod; // Only for paid expenses. Absent asks for the current month up to today.
  offset: number;
};

export function listExpenses(query: ExpensesQuery, signal: AbortSignal) {
  const parameters = new URLSearchParams({
    status: query.status,
    limit: String(DEFAULT_PAGE_SIZE),
    offset: String(query.offset),
  });
  if (query.period) {
    parameters.set("start_date", query.period.start);
    parameters.set("end_date", query.period.end);
  }
  return apiFetch<ExpensesPage>(`/api/v1/expenses?${parameters}`, { signal });
}

export function createExpense(
  input: components["schemas"]["CreateExpenseRequest"],
  signal: AbortSignal,
) {
  return apiFetch<ExpenseConfirmation>(
    "/api/v1/expenses",
    jsonRequest("POST", input, signal),
  );
}

export function updateExpense(
  id: string,
  input: components["schemas"]["UpdateExpenseRequest"],
  signal: AbortSignal,
) {
  return apiFetch<ExpenseConfirmation>(
    `/api/v1/expenses/${encodeURIComponent(id)}`,
    jsonRequest("PATCH", input, signal),
  );
}

export function payExpense(
  id: string,
  input: components["schemas"]["ExpensePaymentInput"],
  signal: AbortSignal,
) {
  return changeExpense(id, "payment", input, signal);
}

export function revertExpensePayment(
  id: string,
  input: components["schemas"]["ExpenseReasonInput"],
  signal: AbortSignal,
) {
  return changeExpense(id, "payment-reversal", input, signal);
}

export function cancelExpense(
  id: string,
  input: components["schemas"]["ExpenseReasonInput"],
  signal: AbortSignal,
) {
  return changeExpense(id, "cancellation", input, signal);
}

function changeExpense(
  id: string,
  action: "payment" | "payment-reversal" | "cancellation",
  input: object,
  signal: AbortSignal,
) {
  return apiFetch<ExpenseConfirmation>(
    `/api/v1/expenses/${encodeURIComponent(id)}/${action}`,
    jsonRequest("POST", input, signal),
  );
}

export function isExpenseConfirmation(
  value: unknown,
): value is ExpenseConfirmation {
  return (
    isRecord(value) &&
    isExpense(value.expense) &&
    isAgendaTimeZone(value.time_zone)
  );
}

/** Mirrors the backend limit, counted in code points. */
export const MAX_CATEGORY_NAME_LENGTH = 60;

const categoriesPath = "/api/v1/expense-categories";

export function listExpenseCategories(signal: AbortSignal) {
  return apiFetch<ExpenseCategoriesResponse>(categoriesPath, { signal });
}

export function createExpenseCategory(name: string, signal: AbortSignal) {
  return apiFetch<ExpenseCategory>(
    categoriesPath,
    jsonRequest("POST", { name }, signal),
  );
}

export function updateExpenseCategory(
  id: string,
  fields: components["schemas"]["UpdateExpenseCategoryRequest"],
  signal: AbortSignal,
) {
  return apiFetch<ExpenseCategory>(
    `${categoriesPath}/${encodeURIComponent(id)}`,
    jsonRequest("PATCH", fields, signal),
  );
}

/** Convenience validation only. Counts the composed form, as the backend does. Expects a trimmed name. */
export function categoryNameMessage(name: string) {
  return name === "" ||
    [...name.normalize("NFC")].length > MAX_CATEGORY_NAME_LENGTH
    ? `Informe um nome com até ${MAX_CATEGORY_NAME_LENGTH} caracteres.`
    : undefined;
}

function jsonRequest(
  method: "POST" | "PATCH",
  body: object,
  signal: AbortSignal,
): ApiFetchOptions {
  return {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    csrf: true,
    signal,
  };
}

export function isExpenseCategoriesResponse(
  value: unknown,
): value is ExpenseCategoriesResponse {
  return (
    isRecord(value) &&
    typeof value.can_write === "boolean" &&
    Array.isArray(value.categories) &&
    value.categories.every(isExpenseCategory)
  );
}

export function isExpensesPage(
  page: unknown,
  query: ExpensesQuery,
): page is ExpensesPage {
  return (
    isRecord(page) &&
    page.status === query.status &&
    isCivilDate(page.today) &&
    isAgendaTimeZone(page.time_zone) &&
    (query.status !== "paid" ||
      isEffectivePeriod(page.start_date, page.end_date, query.period)) &&
    typeof page.can_write === "boolean" &&
    page.limit === DEFAULT_PAGE_SIZE &&
    page.offset === query.offset &&
    typeof page.has_more === "boolean" &&
    Array.isArray(page.expenses) &&
    page.expenses.length <= DEFAULT_PAGE_SIZE &&
    page.expenses.every(
      (expense) => isExpense(expense) && expense.status === query.status,
    )
  );
}

export function isExpense(value: unknown): value is Expense {
  if (
    !isRecord(value) ||
    ![value.id, value.version].every(isText) ||
    !hasExpenseValues(value) ||
    typeof value.overdue !== "boolean"
  )
    return false;
  switch (value.status) {
    case "planned":
      return value.paid_date === undefined;
    case "paid":
      return value.paid_date !== undefined;
    case "canceled":
      return (
        isBookingInstant(value.canceled_at) && isText(value.cancellation_reason)
      );
    default:
      return false;
  }
}

/** Checks the values an expense shares with the entries of its history. */
export function hasExpenseValues(value: Record<string, unknown>) {
  return (
    isText(value.description) &&
    isExpenseCategory(value.category) &&
    typeof value.amount_cents === "number" &&
    Number.isSafeInteger(value.amount_cents) &&
    value.amount_cents >= 1 &&
    isCivilDate(value.planned_date) &&
    (value.paid_date === undefined || isCivilDate(value.paid_date))
  );
}

export function isExpenseCategory(value: unknown): value is ExpenseCategory {
  return (
    isRecord(value) &&
    isText(value.id) &&
    isText(value.name) &&
    (value.kind === "default" || value.kind === "custom") &&
    typeof value.active === "boolean"
  );
}

export function isText(value: unknown): value is string {
  return typeof value === "string" && value.length > 0;
}

function isCivilDate(value: unknown): value is string {
  return typeof value === "string" && isBookingDate(value);
}
