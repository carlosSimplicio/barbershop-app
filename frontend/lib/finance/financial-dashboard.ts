import { apiFetch } from "@/lib/api/client";
import { DEFAULT_PAGE_SIZE, MAX_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  isAgendaReceipt,
  isAgendaTimeZone,
} from "@/lib/appointments/agenda-display";
import {
  isBookingDate,
  isBookingInstant,
  isRecord,
} from "@/lib/establishment/public-booking";
import type { components } from "@/types/generated/api";

import { isEffectivePeriod, type FinancialPeriod } from "./period";
import { isServiceRecordsSummary } from "./service-records";

export type FinancialDashboard =
  components["schemas"]["FinancialDashboardResponse"];
export type DashboardQuery = {
  period?: FinancialPeriod;
  serviceOffset: number;
  expenseOffset: number;
};

export function readFinancialDashboard(
  query: DashboardQuery,
  signal: AbortSignal,
) {
  const parameters = new URLSearchParams({
    limit: String(DEFAULT_PAGE_SIZE),
    offset: String(query.serviceOffset),
    expense_limit: String(DEFAULT_PAGE_SIZE),
    expense_offset: String(query.expenseOffset),
  });
  if (query.period) {
    parameters.set("start_date", query.period.start);
    parameters.set("end_date", query.period.end);
  }
  return apiFetch<FinancialDashboard>(
    `/api/v1/financial-dashboard?${parameters}`,
    { signal },
  );
}

export function isFinancialDashboard(
  value: unknown,
  query: DashboardQuery,
): value is FinancialDashboard {
  if (
    !isRecord(value) ||
    !isEffectivePeriod(value.start_date, value.end_date, query.period) ||
    !isAgendaTimeZone(value.time_zone) ||
    !isServiceRecordsSummary(value.summary) ||
    !isDashboardPage(value.service_records, query.serviceOffset) ||
    !value.service_records.items.every(isDashboardRecord)
  )
    return false;

  const expenses = value.expenses;
  return (
    isDashboardPage(expenses, query.expenseOffset) &&
    isCents(expenses.total_cents) &&
    expenses.total_cents >= 0 &&
    isCents(expenses.net_income_cents) &&
    expenses.items.every(isPaidExpense)
  );
}

function isDashboardPage(
  value: unknown,
  offset: number,
): value is Record<string, unknown> & {
  items: unknown[];
} {
  return (
    isRecord(value) &&
    value.limit === DEFAULT_PAGE_SIZE &&
    value.offset === offset &&
    offset >= 0 &&
    offset <= MAX_PAGE_OFFSET &&
    typeof value.has_more === "boolean" &&
    Array.isArray(value.items) &&
    value.items.length <= DEFAULT_PAGE_SIZE &&
    (!value.has_more || value.items.length === DEFAULT_PAGE_SIZE)
  );
}

function isDashboardRecord(record: unknown) {
  return (
    isRecord(record) &&
    [
      record.id,
      record.professional_id,
      record.professional_name,
      record.service_id,
      record.service_name,
    ].every(isNonEmptyString) &&
    isBookingInstant(record.recognized_at) &&
    isAgendaReceipt(record)
  );
}

function isPaidExpense(expense: unknown) {
  return (
    isRecord(expense) &&
    [expense.id, expense.description, expense.category_name].every(
      isNonEmptyString,
    ) &&
    typeof expense.paid_date === "string" &&
    isBookingDate(expense.paid_date) &&
    isCents(expense.amount_cents) &&
    expense.amount_cents > 0
  );
}

function isNonEmptyString(value: unknown): value is string {
  return typeof value === "string" && value.length > 0;
}

function isCents(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value);
}
