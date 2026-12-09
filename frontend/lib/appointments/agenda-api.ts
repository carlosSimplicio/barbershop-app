import { apiFetch } from "@/lib/api/client";
import { DEFAULT_PAGE_SIZE } from "@/lib/api/pagination";
import type { components } from "@/types/generated/api";

export type AgendaAppointment =
  components["schemas"]["OperationalAgendaAppointment"];
export type AgendaPage = components["schemas"]["OperationalAgendaResponse"];

export type AgendaQuery = {
  date?: string;
  professionalId?: string;
  offset: number;
};

export function listAgenda(query: AgendaQuery, signal: AbortSignal) {
  const params = new URLSearchParams({
    limit: String(DEFAULT_PAGE_SIZE),
    offset: String(query.offset),
  });
  if (query.date) params.set("date", query.date);
  if (query.professionalId) params.set("professional_id", query.professionalId);
  return apiFetch<AgendaPage>(`/api/v1/appointments?${params}`, { signal });
}
