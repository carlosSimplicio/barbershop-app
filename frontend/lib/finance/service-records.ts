import { apiFetch } from "@/lib/api/client";
import {
  DEFAULT_PAGE_SIZE,
  FIRST_PAGE_OFFSET,
  MAX_PAGE_OFFSET,
} from "@/lib/api/pagination";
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

export type ServiceRecordsPage =
  components["schemas"]["ServiceRecordsResponse"];
export type ServiceRecord = components["schemas"]["ServiceRecord"];
export type ServiceRecordsSummary =
  components["schemas"]["ServiceRecordsSummary"];
export type ServicePeriod = { start: string; end: string };
export type ServiceRecordsQuery = {
  period?: ServicePeriod; // Absent asks for the current month up to today.
  offset: number;
};
export type ServicePeriodErrors = Partial<Record<keyof ServicePeriod, string>>;

/** Mirrors the backend limit: one year, leap years included. */
export const MAX_SERVICE_PERIOD_DAYS = 366;
const millisecondsPerDay = 86_400_000;

export const servicePeriodMessages = {
  startRequired: "Informe a data inicial do período.",
  endRequired: "Informe a data final do período.",
  order: "Informe uma data final igual ou posterior à inicial.",
  tooLong: `Informe um período de até ${MAX_SERVICE_PERIOD_DAYS} dias.`,
};

export function listServiceRecords(
  query: ServiceRecordsQuery,
  signal: AbortSignal,
) {
  const parameters = new URLSearchParams({
    limit: String(DEFAULT_PAGE_SIZE),
    offset: String(query.offset),
  });
  if (query.period) {
    parameters.set("start_date", query.period.start);
    parameters.set("end_date", query.period.end);
  }
  return apiFetch<ServiceRecordsPage>(`/api/v1/service-records?${parameters}`, {
    signal,
  });
}

/** Convenience validation only; the backend keeps the authoritative rules. */
export function validateServicePeriod(
  period: ServicePeriod,
): ServicePeriodErrors {
  const errors: ServicePeriodErrors = {};
  if (!isBookingDate(period.start))
    errors.start = servicePeriodMessages.startRequired;
  if (!isBookingDate(period.end))
    errors.end = servicePeriodMessages.endRequired;
  if (errors.start || errors.end) return errors;
  const days = periodDays(period);
  if (days < 1) errors.end = servicePeriodMessages.order;
  else if (days > MAX_SERVICE_PERIOD_DAYS)
    errors.end = servicePeriodMessages.tooLong;
  return errors;
}

function hasPeriodErrors(period: ServicePeriod) {
  return Object.keys(validateServicePeriod(period)).length > 0;
}

function periodDays({ start, end }: ServicePeriod) {
  return (
    (Date.parse(`${end}T00:00:00Z`) - Date.parse(`${start}T00:00:00Z`)) /
      millisecondsPerDay +
    1
  );
}

export function isServiceRecordsPage(
  page: unknown,
  query: ServiceRecordsQuery,
  professionalId: string,
): page is ServiceRecordsPage {
  if (
    !isRecord(page) ||
    typeof page.start_date !== "string" ||
    typeof page.end_date !== "string" ||
    hasPeriodErrors({ start: page.start_date, end: page.end_date }) ||
    (query.period !== undefined &&
      (page.start_date !== query.period.start ||
        page.end_date !== query.period.end)) ||
    !isAgendaTimeZone(page.time_zone) ||
    page.limit !== DEFAULT_PAGE_SIZE ||
    page.offset !== query.offset ||
    page.offset < FIRST_PAGE_OFFSET ||
    page.offset > MAX_PAGE_OFFSET ||
    typeof page.has_more !== "boolean" ||
    !isServiceRecordsSummary(page.summary) ||
    !Array.isArray(page.service_records) ||
    page.service_records.length > page.limit
  )
    return false;
  return page.service_records.every(
    (record) =>
      isServiceRecord(record) && record.professional_id === professionalId,
  );
}

function isServiceRecordsSummary(
  value: unknown,
): value is ServiceRecordsSummary {
  if (!isRecord(value)) return false;
  const amounts = [
    value.completed_count,
    value.revenue_cents,
    value.commission_cents,
    value.average_ticket_cents,
  ];
  return (
    amounts.every(
      (amount) =>
        typeof amount === "number" &&
        Number.isSafeInteger(amount) &&
        amount >= 0,
    ) &&
    // Without services, the average ticket is zero instead of a division by zero.
    (value.completed_count !== 0 || value.average_ticket_cents === 0)
  );
}

function isServiceRecord(value: unknown): value is ServiceRecord {
  return (
    isRecord(value) &&
    [
      value.id,
      value.professional_id,
      value.professional_name,
      value.service_id,
      value.service_name,
    ].every((field) => typeof field === "string" && field.length > 0) &&
    (value.appointment_id === undefined ||
      (typeof value.appointment_id === "string" &&
        value.appointment_id.length > 0)) &&
    (value.client_name === undefined ||
      (typeof value.client_name === "string" &&
        value.client_name.length > 0)) &&
    isBookingInstant(value.occurred_at) &&
    isBookingInstant(value.completed_at) &&
    (value.voided_at === undefined || isBookingInstant(value.voided_at)) &&
    isAgendaReceipt(value)
  );
}
