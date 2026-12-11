import { apiFetch } from "@/lib/api/client";
import { DEFAULT_PAGE_SIZE } from "@/lib/api/pagination";
import type { components } from "@/types/generated/api";

type AgendaResponse = components["schemas"]["OperationalAgendaResponse"];

type AgendaAppointmentResponse =
  components["schemas"]["OperationalAgendaAppointment"];

// During a backend rollout, older responses can still lack the registered price.
export type AgendaAppointment = Omit<
  AgendaAppointmentResponse,
  "price_cents"
> & {
  price_cents?: AgendaAppointmentResponse["price_cents"];
};
// During a backend rollout, older responses can still lack the clock sample.
// Those that predate walk-ins also lack their list.
export type AgendaPage = Omit<
  AgendaResponse,
  "as_of" | "appointments" | "walk_ins"
> & {
  as_of?: AgendaResponse["as_of"];
  appointments: AgendaAppointment[];
  walk_ins?: AgendaWalkIn[];
};
export type AgendaWalkIn = components["schemas"]["WalkIn"];
export type AgendaWalkInInput = components["schemas"]["WalkInInput"];
export type AgendaWalkInConfirmation =
  components["schemas"]["WalkInConfirmation"];
export type AgendaCompletion =
  components["schemas"]["OperationalAgendaCompletion"];
export type AgendaReceipt = components["schemas"]["OperationalAgendaReceipt"];
export type AgendaPaymentMethod =
  components["schemas"]["OperationalAgendaPaymentMethod"];
export type AgendaAlert = components["schemas"]["OperationalAgendaAlert"];
export type AgendaAlertsPage =
  components["schemas"]["OperationalAgendaAlertsResponse"];
export type AgendaHistoryPage =
  components["schemas"]["OperationalAgendaHistoryResponse"];
export type AgendaHistoryItem =
  components["schemas"]["OperationalAgendaHistoryItem"];
export type WalkInHistoryPage = components["schemas"]["WalkInHistoryResponse"];
export type WalkInHistoryItem = components["schemas"]["WalkInHistoryItem"];
export type AgendaHistorySnapshot =
  components["schemas"]["OperationalAgendaReschedulingSnapshot"];
export type AgendaBooking =
  components["schemas"]["OperationalBookingConfirmation"];
export type AgendaBookingInput =
  components["schemas"]["PublicAppointmentInput"];
export type AgendaReschedulingInput =
  components["schemas"]["OperationalReschedulingInput"];
export type AgendaCancellationInput =
  components["schemas"]["OperationalCancellationInput"];
export type AgendaNoShowInput = components["schemas"]["OperationalNoShowInput"];
export type AgendaCompletionInput =
  components["schemas"]["OperationalCompletionInput"];
export type AgendaCompletionCorrectionInput =
  components["schemas"]["OperationalCompletionCorrectionInput"];
export type AgendaCompletionVoidInput =
  components["schemas"]["OperationalCompletionVoidInput"];
export type AgendaStateCorrectionInput =
  components["schemas"]["OperationalStateCorrectionInput"];
export type AgendaAvailability =
  components["schemas"]["PublicReschedulingAvailabilityResponse"];

export type AgendaTarget = {
  serviceId: string;
  professionalId: string;
  date: string;
};

export type AgendaQuery = {
  date?: string;
  professionalId?: string;
} & (
  | { offset: number; appointmentId?: never }
  | { appointmentId: string; offset?: never }
);

export function listAgenda(query: AgendaQuery, signal: AbortSignal) {
  const params = new URLSearchParams({
    limit: String(DEFAULT_PAGE_SIZE),
  });
  if (query.offset !== undefined) params.set("offset", String(query.offset));
  else params.set("appointment_id", query.appointmentId);
  if (query.date) params.set("date", query.date);
  if (query.professionalId) params.set("professional_id", query.professionalId);
  return apiFetch<AgendaPage>(`/api/v1/appointments?${params}`, { signal });
}

export function listAgendaAlerts(offset: number, signal: AbortSignal) {
  const params = new URLSearchParams({
    limit: String(DEFAULT_PAGE_SIZE),
    offset: String(offset),
  });
  return apiFetch<AgendaAlertsPage>(`/api/v1/appointments/alerts?${params}`, {
    signal,
  });
}

export function listAgendaHistory(
  id: string,
  offset: number,
  signal: AbortSignal,
) {
  return apiFetch<AgendaHistoryPage>(
    `/api/v1/appointments/${encodeURIComponent(id)}/history?${historyQuery(offset)}`,
    { signal },
  );
}

export function listWalkInHistory(
  id: string,
  offset: number,
  signal: AbortSignal,
) {
  return apiFetch<WalkInHistoryPage>(
    `/api/v1/walk-ins/${encodeURIComponent(id)}/history?${historyQuery(offset)}`,
    { signal },
  );
}

function historyQuery(offset: number) {
  return new URLSearchParams({
    limit: String(DEFAULT_PAGE_SIZE),
    offset: String(offset),
  });
}

export function listAgendaOptions(signal: AbortSignal) {
  return apiFetch<components["schemas"]["PublicBookingOptionsResponse"]>(
    "/api/v1/appointments/options",
    { signal },
  );
}

export function getAgendaAvailability(
  target: AgendaTarget,
  signal: AbortSignal,
  origin?: Pick<AgendaAppointment, "id" | "version">,
) {
  const params = new URLSearchParams({
    service_id: target.serviceId,
    professional_id: target.professionalId,
    date: target.date,
  });
  if (origin) {
    params.set("appointment_id", origin.id);
    params.set("version", origin.version);
  }
  return apiFetch<AgendaAvailability>(
    `/api/v1/appointments/availability?${params}`,
    { signal },
  );
}

export function createAgendaBooking(
  input: AgendaBookingInput,
  signal: AbortSignal,
) {
  return postBooking("/api/v1/appointments", input, signal);
}

export function rescheduleAgendaBooking(
  id: string,
  input: AgendaReschedulingInput,
  signal: AbortSignal,
) {
  return postBooking(
    `/api/v1/appointments/${encodeURIComponent(id)}/reschedule`,
    input,
    signal,
  );
}

export function cancelAgendaBooking(
  id: string,
  input: AgendaCancellationInput,
  signal: AbortSignal,
) {
  return postBooking(
    `/api/v1/appointments/${encodeURIComponent(id)}/cancellation`,
    input,
    signal,
  );
}

export function markAgendaNoShow(
  id: string,
  input: AgendaNoShowInput,
  signal: AbortSignal,
) {
  return postBooking(
    `/api/v1/appointments/${encodeURIComponent(id)}/no-show`,
    input,
    signal,
  );
}

export function completeAgendaBooking(
  id: string,
  input: AgendaCompletionInput,
  signal: AbortSignal,
) {
  return postBooking(
    `/api/v1/appointments/${encodeURIComponent(id)}/completion`,
    input,
    signal,
  );
}

export function correctAgendaCompletion(
  id: string,
  input: AgendaCompletionCorrectionInput,
  signal: AbortSignal,
) {
  return postBooking(
    `/api/v1/appointments/${encodeURIComponent(id)}/completion-correction`,
    input,
    signal,
  );
}

export function voidAgendaCompletion(
  id: string,
  input: AgendaCompletionVoidInput,
  signal: AbortSignal,
) {
  return postBooking(
    `/api/v1/appointments/${encodeURIComponent(id)}/completion-void`,
    input,
    signal,
  );
}

export function correctAgendaState(
  id: string,
  input: AgendaStateCorrectionInput,
  signal: AbortSignal,
) {
  return postBooking(
    `/api/v1/appointments/${encodeURIComponent(id)}/state-correction`,
    input,
    signal,
  );
}

export function correctWalkIn(
  id: string,
  input: AgendaCompletionCorrectionInput,
  signal: AbortSignal,
) {
  return postAgenda<AgendaWalkInConfirmation>(
    `/api/v1/walk-ins/${encodeURIComponent(id)}/correction`,
    input,
    signal,
  );
}

export function voidWalkIn(
  id: string,
  input: AgendaCompletionVoidInput,
  signal: AbortSignal,
) {
  return postAgenda<AgendaWalkInConfirmation>(
    `/api/v1/walk-ins/${encodeURIComponent(id)}/void`,
    input,
    signal,
  );
}

export function registerWalkIn(input: AgendaWalkInInput, signal: AbortSignal) {
  return postAgenda<AgendaWalkInConfirmation>(
    "/api/v1/walk-ins",
    input,
    signal,
  );
}

function postBooking(
  path: `/api/v1/${string}`,
  input:
    | AgendaBookingInput
    | AgendaReschedulingInput
    | AgendaCancellationInput
    | AgendaNoShowInput
    | AgendaCompletionInput
    | AgendaCompletionCorrectionInput
    | AgendaCompletionVoidInput
    | AgendaStateCorrectionInput,
  signal: AbortSignal,
) {
  return postAgenda<AgendaBooking>(path, input, signal);
}

function postAgenda<Confirmation>(
  path: `/api/v1/${string}`,
  input: object,
  signal: AbortSignal,
) {
  return apiFetch<Confirmation>(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    csrf: true,
    body: JSON.stringify(input),
    signal,
  });
}
