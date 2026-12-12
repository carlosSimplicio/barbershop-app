import { apiFetch } from "@/lib/api/client";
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
    ![value.id, value.version, value.description].every(isText) ||
    !isExpenseCategory(value.category) ||
    typeof value.amount_cents !== "number" ||
    !Number.isSafeInteger(value.amount_cents) ||
    value.amount_cents < 1 ||
    !isCivilDate(value.planned_date) ||
    !(value.paid_date === undefined || isCivilDate(value.paid_date)) ||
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

export function isExpenseCategory(value: unknown): value is ExpenseCategory {
  return (
    isRecord(value) &&
    isText(value.id) &&
    isText(value.name) &&
    (value.kind === "default" || value.kind === "custom") &&
    typeof value.active === "boolean"
  );
}

function isText(value: unknown): value is string {
  return typeof value === "string" && value.length > 0;
}

function isCivilDate(value: unknown): value is string {
  return typeof value === "string" && isBookingDate(value);
}
