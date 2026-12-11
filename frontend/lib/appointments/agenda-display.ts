import {
  DEFAULT_PAGE_SIZE,
  FIRST_PAGE_OFFSET,
  MAX_PAGE_OFFSET,
} from "@/lib/api/pagination";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  isBookingInstant,
  isBookingSlot,
  isRecord,
} from "@/lib/establishment/public-booking";
import type {
  AgendaAppointment,
  AgendaCompletion,
  AgendaPage,
  AgendaPaymentMethod,
  AgendaQuery,
  AgendaReceipt,
  AgendaWalkIn,
} from "./agenda-api";

export const agendaStates = {
  scheduled: "Agendado",
  completed: "Concluído",
  canceled: "Cancelado",
  no_show: "Não compareceu",
} satisfies Record<AgendaAppointment["state"], string>;

export const agendaPaymentMethods = {
  pix: "Pix",
  card: "Cartão",
  cash: "Dinheiro",
} satisfies Record<AgendaPaymentMethod, string>;

export const maximumTimerDelay = 2 ** 31 - 1;
const maximumAgendaAmountCents = 2 ** 31 - 1;

export function isAgendaPage(page: AgendaPage, query: AgendaQuery): boolean {
  if (
    !page ||
    !Number.isFinite(Date.parse(`${page.date}T00:00:00Z`)) ||
    (query.date && page.date !== query.date) ||
    !isAgendaTimeZone(page.time_zone) ||
    (page.as_of !== undefined && !isBookingInstant(page.as_of)) ||
    page.limit !== DEFAULT_PAGE_SIZE ||
    !Number.isInteger(page.offset) ||
    page.offset < FIRST_PAGE_OFFSET ||
    page.offset > MAX_PAGE_OFFSET ||
    (query.offset !== undefined && page.offset !== query.offset) ||
    typeof page.has_more !== "boolean" ||
    typeof page.can_write !== "boolean" ||
    !Array.isArray(page.appointments) ||
    (page.walk_ins !== undefined && !Array.isArray(page.walk_ins)) ||
    page.appointments.length + (page.walk_ins?.length ?? 0) > page.limit
  )
    return false;

  return (
    page.appointments.every(isAgendaAppointment) &&
    (page.walk_ins ?? []).every(isAgendaWalkIn) &&
    [...page.appointments, ...(page.walk_ins ?? [])].every(
      (item) =>
        !query.professionalId || item.professional_id === query.professionalId,
    ) &&
    (query.appointmentId === undefined ||
      page.offset === FIRST_PAGE_OFFSET ||
      (page.offset % page.limit === 0 &&
        page.appointments.some((item) => item.id === query.appointmentId)))
  );
}

export function isAgendaTimeZone(value: unknown): value is string {
  if (typeof value !== "string") return false;
  try {
    new Intl.DateTimeFormat("pt-BR", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}

export function isAgendaAppointment(
  value: unknown,
): value is AgendaAppointment {
  if (!isRecord(value)) return false;
  return (
    [
      value.id,
      value.professional_id,
      value.service_id,
      value.client_name,
      value.professional_name,
      value.service_name,
      value.version,
    ].every((field) => typeof field === "string" && field.length > 0) &&
    typeof value.state === "string" &&
    Object.hasOwn(agendaStates, value.state) &&
    hasValidAgendaFinancialDetails(value) &&
    isBookingSlot(value)
  );
}

export function isAgendaWalkIn(value: unknown): value is AgendaWalkIn {
  return (
    isRecord(value) &&
    [
      value.id,
      value.professional_id,
      value.service_id,
      value.professional_name,
      value.service_name,
      value.version,
    ].every((field) => typeof field === "string" && field.length > 0) &&
    (value.client_name === undefined ||
      (typeof value.client_name === "string" &&
        value.client_name.length > 0)) &&
    isBookingInstant(value.occurred_at) &&
    isBookingInstant(value.registered_at) &&
    isAgendaAmount(value.price_cents) &&
    isAgendaCompletion(value.completion)
  );
}

function hasValidAgendaFinancialDetails({
  price_cents: priceCents,
  state,
  completion,
}: Record<string, unknown>): boolean {
  // Older agenda responses omit both the price and the financial record.
  if (priceCents === undefined) return completion === undefined;
  if (!isAgendaAmount(priceCents)) return false;
  if (state !== "completed") return completion === undefined;
  // The owner may charge an amount other than the registered price.
  return isAgendaCompletion(completion);
}

function isAgendaCompletion(value: unknown): value is AgendaCompletion {
  return (
    isRecord(value) &&
    isBookingInstant(value.completed_at) &&
    (value.voided_at === undefined || isBookingInstant(value.voided_at)) &&
    isAgendaReceipt(value)
  );
}

export function isAgendaReceipt(value: unknown): value is AgendaReceipt {
  return (
    isRecord(value) &&
    isAgendaAmount(value.charged_amount_cents) &&
    isAgendaAmount(value.commission_amount_cents) &&
    value.commission_amount_cents <= value.charged_amount_cents &&
    (value.charged_amount_cents > 0
      ? isAgendaPaymentMethod(value.payment_method)
      : value.payment_method === undefined)
  );
}

export function isAgendaAmount(value: unknown): value is number {
  return (
    typeof value === "number" &&
    Number.isInteger(value) &&
    value >= 0 &&
    value <= maximumAgendaAmountCents
  );
}

export function isAgendaPaymentMethod(
  value: unknown,
): value is AgendaPaymentMethod {
  return (
    typeof value === "string" && Object.hasOwn(agendaPaymentMethods, value)
  );
}

export function describeAgendaPayment(receipt: AgendaReceipt): string {
  const amount = formatOfferingPrice(receipt.charged_amount_cents);
  return receipt.payment_method
    ? `${amount} · ${agendaPaymentMethods[receipt.payment_method]}`
    : amount;
}

export function agendaTimeFormatters(timeZone: string) {
  const civilDate = new Intl.DateTimeFormat("pt-BR", { timeZone });
  const time = new Intl.DateTimeFormat("pt-BR", {
    timeZone,
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZoneName: "longOffset",
  });
  return { civilDate, time };
}

export function agendaInstantLabel(instant: string, timeZone: string) {
  const { civilDate, time } = agendaTimeFormatters(timeZone);
  const value = new Date(instant);
  return `${civilDate.format(value)} às ${time.format(value)}`;
}

export function walkInClientLabel(walkIn: AgendaWalkIn) {
  return walkIn.client_name ?? "Cliente não identificado";
}
