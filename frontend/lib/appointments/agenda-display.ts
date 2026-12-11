import { DEFAULT_PAGE_SIZE } from "@/lib/api/pagination";
import { isBookingSlot, isRecord } from "@/lib/establishment/public-booking";
import type { AgendaAppointment, AgendaPage, AgendaQuery } from "./agenda-api";

export const agendaStates = {
  scheduled: "Agendado",
  completed: "Concluído",
  canceled: "Cancelado",
  no_show: "Não compareceu",
} satisfies Record<AgendaAppointment["state"], string>;

export const maximumTimerDelay = 2 ** 31 - 1;

export function isAgendaPage(page: AgendaPage, query: AgendaQuery): boolean {
  if (
    !page ||
    !Number.isFinite(Date.parse(`${page.date}T00:00:00Z`)) ||
    (query.date && page.date !== query.date) ||
    !isAgendaTimeZone(page.time_zone) ||
    page.limit !== DEFAULT_PAGE_SIZE ||
    page.offset !== query.offset ||
    typeof page.has_more !== "boolean" ||
    typeof page.can_write !== "boolean" ||
    !Array.isArray(page.appointments) ||
    page.appointments.length > page.limit
  )
    return false;

  return page.appointments.every(
    (item) =>
      isAgendaAppointment(item) &&
      (!query.professionalId || item.professional_id === query.professionalId),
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
    isBookingSlot(value)
  );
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
