import { DEFAULT_PAGE_SIZE } from "@/lib/api/pagination";
import type { AgendaAppointment, AgendaPage, AgendaQuery } from "./agenda-api";

export const agendaStates = {
  scheduled: "Agendado",
  completed: "Concluído",
  canceled: "Cancelado",
  no_show: "Não compareceu",
} satisfies Record<AgendaAppointment["state"], string>;

export function isAgendaPage(page: AgendaPage, query: AgendaQuery): boolean {
  if (
    !page ||
    !Number.isFinite(Date.parse(`${page.date}T00:00:00Z`)) ||
    (query.date && page.date !== query.date) ||
    typeof page.time_zone !== "string" ||
    page.limit !== DEFAULT_PAGE_SIZE ||
    page.offset !== query.offset ||
    typeof page.has_more !== "boolean" ||
    typeof page.can_write !== "boolean" ||
    !Array.isArray(page.appointments) ||
    page.appointments.length > page.limit
  )
    return false;

  try {
    new Intl.DateTimeFormat("pt-BR", { timeZone: page.time_zone });
  } catch {
    return false;
  }

  return page.appointments.every(
    (item) =>
      item &&
      [
        item.id,
        item.professional_id,
        item.service_id,
        item.client_name,
        item.professional_name,
        item.service_name,
        item.version,
      ].every((value) => typeof value === "string" && value.length > 0) &&
      Number.isFinite(Date.parse(item.starts_at)) &&
      Number.isFinite(Date.parse(item.ends_at)) &&
      Object.hasOwn(agendaStates, item.state) &&
      (!query.professionalId || item.professional_id === query.professionalId),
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
