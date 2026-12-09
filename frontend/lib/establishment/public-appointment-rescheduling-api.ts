import { publicApiFetch } from "@/lib/api/transport";
import type { components } from "@/types/generated/api";

import {
  isBookingID,
  isBookingOptions,
  isBookingSlot,
  isRecord,
  publicBookingEndpoint,
} from "./public-booking";
import { isBookingTerms } from "./public-booking-api";

type OptionsInput = components["schemas"]["PublicReschedulingReservationInput"];
type AvailabilityInput =
  components["schemas"]["PublicReschedulingAvailabilityInput"];
export type ReschedulingInput =
  components["schemas"]["PublicReschedulingInput"];
export type ReschedulingOptions =
  components["schemas"]["PublicReschedulingOptionsResponse"];
export type ReschedulingAvailability =
  components["schemas"]["PublicReschedulingAvailabilityResponse"];
export type ReschedulingConfirmation =
  components["schemas"]["PublicReschedulingConfirmation"];
type Reservation = components["schemas"]["PublicReschedulingReservation"];
type Resource = Extract<
  Parameters<typeof publicBookingEndpoint>[1],
  `appointments/reschedule${string}`
>;

export type ReschedulingFailure =
  | {
      state:
        | "deadline"
        | "schedule_unavailable"
        | "unavailable"
        | "changed"
        | "slot"
        | "unchanged"
        | "error";
    }
  | { state: "limited"; retryAfterSeconds: number | undefined }
  | { state: "terms"; slotAvailable: boolean };
export type ReschedulingResult<T> =
  { state: "ready"; value: T } | ReschedulingFailure;

const reschedulingRequestTimeoutMs = 12_000;

export function getReschedulingOptions(
  slug: string,
  input: OptionsInput,
  signal: AbortSignal,
) {
  return requestRescheduling<ReschedulingOptions>(
    slug,
    "appointments/reschedule/options",
    input,
    signal,
    (value): value is ReschedulingOptions =>
      isRecord(value) &&
      isReservation(value.reservation) &&
      value.reservation.id === input.appointment_id &&
      isBookingOptions(value.catalog) &&
      isTimeZone(value.catalog.time_zone),
  );
}

export function getReschedulingAvailability(
  slug: string,
  input: AvailabilityInput,
  timeZone: string,
  signal: AbortSignal,
) {
  return requestRescheduling<ReschedulingAvailability>(
    slug,
    "appointments/reschedule/availability",
    input,
    signal,
    (value): value is ReschedulingAvailability => {
      if (
        !isRecord(value) ||
        value.date !== input.date ||
        !isBookingTerms(value.terms)
      ) {
        return false;
      }
      const { slots, terms } = value;
      return (
        Array.isArray(slots) &&
        slots.every((slot: unknown) =>
          hasDuration(slot, terms.duration_minutes),
        )
      );
    },
    timeZone,
  );
}

export function confirmRescheduling(
  slug: string,
  input: ReschedulingInput,
  signal: AbortSignal,
) {
  return requestRescheduling<ReschedulingConfirmation>(
    slug,
    "appointments/reschedule",
    input,
    signal,
    (value): value is ReschedulingConfirmation => {
      if (!isRecord(value) || !isReservation(value.reservation)) return false;
      const { reservation } = value;
      return (
        reservation.id === input.appointment_id &&
        reservation.version !== input.version &&
        reservation.service_id === input.service_id &&
        reservation.professional_id === input.professional_id &&
        Date.parse(reservation.starts_at) === Date.parse(input.starts_at) &&
        reservation.price_cents === input.expected_price_cents &&
        reservation.duration_minutes === input.expected_duration_minutes
      );
    },
    input.time_zone,
  );
}

async function requestRescheduling<T>(
  slug: string,
  resource: Resource,
  input: object,
  signal: AbortSignal,
  isExpected: (value: unknown) => value is T,
  expectedTimeZone?: string,
): Promise<ReschedulingResult<T>> {
  try {
    const result = await publicApiFetch<unknown>(
      publicBookingEndpoint(slug, resource),
      {
        method: "POST",
        cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(input),
        signal: AbortSignal.any([
          signal,
          AbortSignal.timeout(reschedulingRequestTimeoutMs),
        ]),
      },
    );
    // Times are rendered in the zone loaded with the options; a response in
    // another zone means the reservation must be looked up again.
    if (
      expectedTimeZone !== undefined &&
      result.state === "success" &&
      result.status === 200 &&
      isRecord(result.data) &&
      result.data.time_zone !== expectedTimeZone
    ) {
      return { state: "changed" };
    }
    if (
      result.state === "success" &&
      result.status === 200 &&
      isExpected(result.data)
    ) {
      return { state: "ready", value: result.data };
    }
    if (result.state !== "error") return { state: "error" };
    const { status, error } = result;
    if (status === 403 && error.code === "schedule_unavailable")
      return { state: "schedule_unavailable" };
    if (status === 404 && error.code === "not_found")
      return { state: "unavailable" };
    if (status === 429 && error.code === "rate_limited")
      return { state: "limited", retryAfterSeconds: result.retryAfterSeconds };
    if (status === 409) {
      switch (error.code) {
        case "rescheduling_deadline_passed":
          return { state: "deadline" };
        case "appointment_changed":
        case "operation_conflict":
        case "time_zone_changed":
          return { state: "changed" };
        case "slot_unavailable":
          return { state: "slot" };
        case "appointment_unchanged":
          return { state: "unchanged" };
        case "terms_changed": {
          const payload: unknown = error;
          if (
            isRecord(payload) &&
            isBookingTerms(payload.current_terms) &&
            typeof payload.slot_available === "boolean"
          ) {
            return {
              state: "terms",
              slotAvailable: payload.slot_available,
            };
          }
        }
      }
    }
  } catch {
    // A failed write can be retried explicitly with its original operation key.
  }
  return { state: "error" };
}

function isReservation(value: unknown): value is Reservation {
  if (
    !isRecord(value) ||
    !isBookingID(value.id) ||
    !isBookingID(value.service_id) ||
    !isBookingID(value.professional_id) ||
    typeof value.version !== "string" ||
    value.version === "" ||
    typeof value.service_name !== "string" ||
    value.service_name.trim() === "" ||
    typeof value.professional_name !== "string" ||
    value.professional_name.trim() === "" ||
    !isBookingTerms(value)
  ) {
    return false;
  }
  return hasDuration(value, value.duration_minutes);
}

function hasDuration(value: unknown, minutes: number) {
  return (
    isBookingSlot(value) &&
    Date.parse(value.ends_at) - Date.parse(value.starts_at) === minutes * 60_000
  );
}

function isTimeZone(value: string) {
  try {
    new Intl.DateTimeFormat("pt-BR", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}
