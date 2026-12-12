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
export type DashboardFilterOption = { id: string; label: string };
export type DashboardFilters = {
  professional?: DashboardFilterOption;
  service?: DashboardFilterOption;
  paymentMethod?: components["schemas"]["OperationalAgendaPaymentMethod"];
};
export type DashboardQuery = {
  filters?: DashboardFilters;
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
  const filters = query.filters;
  if (filters?.professional)
    parameters.set("professional_id", filters.professional.id);
  if (filters?.service) parameters.set("service_id", filters.service.id);
  if (filters?.paymentMethod)
    parameters.set("payment_method", filters.paymentMethod);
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
    typeof value.start_date !== "string" ||
    typeof value.end_date !== "string" ||
    !isEffectivePeriod(value.start_date, value.end_date, query.period) ||
    !isAgendaTimeZone(value.time_zone) ||
    !isServiceRecordsSummary(value.summary) ||
    !isDashboardPage(value.service_records, query.serviceOffset)
  )
    return false;

  const period = { start: value.start_date, end: value.end_date };
  const recognitionDates = new Intl.DateTimeFormat(
    "en-CA-u-ca-iso8601-nu-latn",
    {
      timeZone: value.time_zone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      era: "short",
    },
  );
  if (
    !value.service_records.items.every((record) =>
      isDashboardRecord(record, query.filters, period, recognitionDates),
    )
  )
    return false;

  const filters = query.filters;
  if (filters?.professional || filters?.service || filters?.paymentMethod) {
    return value.expenses === undefined;
  }
  const expenses = value.expenses;
  return (
    isDashboardPage(expenses, query.expenseOffset) &&
    isCents(expenses.total_cents) &&
    expenses.total_cents >= 0 &&
    isCents(expenses.net_income_cents) &&
    expenses.items.every((expense) => isPaidExpense(expense, period))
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

function isDashboardRecord(
  record: unknown,
  filters: DashboardFilters | undefined,
  period: FinancialPeriod,
  recognitionDates: Intl.DateTimeFormat,
) {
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
    isRecognitionInPeriod(record.recognized_at, period, recognitionDates) &&
    (!filters?.professional ||
      record.professional_id === filters.professional.id) &&
    (!filters?.service || record.service_id === filters.service.id) &&
    (!filters?.paymentMethod ||
      record.payment_method === filters.paymentMethod) &&
    isAgendaReceipt(record)
  );
}

function isPaidExpense(expense: unknown, period: FinancialPeriod) {
  return (
    isRecord(expense) &&
    [expense.id, expense.description, expense.category_name].every(
      isNonEmptyString,
    ) &&
    typeof expense.paid_date === "string" &&
    isBookingDate(expense.paid_date) &&
    includesCivilDate(period, expense.paid_date) &&
    isCents(expense.amount_cents) &&
    expense.amount_cents > 0
  );
}

function isRecognitionInPeriod(
  instant: string,
  period: FinancialPeriod,
  formatter: Intl.DateTimeFormat,
) {
  const { year, month, day, era } = Object.fromEntries(
    formatter
      .formatToParts(new Date(instant))
      .map(({ type, value }) => [type, value]),
  );
  // Intl numbers BC years from 1, while ISO represents that year as 0000.
  const isoYear = era === "BC" ? 1 - Number(year) : Number(year);
  return (
    isoYear >= 0 &&
    isoYear <= 9999 &&
    includesCivilDate(
      period,
      `${String(isoYear).padStart(4, "0")}-${month}-${day}`,
    )
  );
}

function includesCivilDate({ start, end }: FinancialPeriod, day: string) {
  return day >= start && day <= end;
}

function isNonEmptyString(value: unknown): value is string {
  return typeof value === "string" && value.length > 0;
}

function isCents(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value);
}
