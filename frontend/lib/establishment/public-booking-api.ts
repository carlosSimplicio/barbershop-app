import { publicApiFetch } from "@/lib/api/transport";
import { OFFERING_LIMITS } from "@/lib/catalog/offering-limits";
import type { components } from "@/types/generated/api";

import {
  isBookingSlot,
  isRecord,
  publicBookingEndpoint,
  type BookingSlot,
} from "./public-booking";

export type AvailabilitySelection = {
  serviceId: string;
  professionalId: string;
  date: string;
  timeZone: string;
};

export type PublicAvailability =
  | { state: "ready"; slots: BookingSlot[] }
  | { state: "unavailable" | "changed" | "error" };

export type BookingInput = components["schemas"]["PublicAppointmentInput"];
export type BookingConfirmation =
  components["schemas"]["PublicAppointmentConfirmation"];
export type BookingTerms = components["schemas"]["PublicAppointmentTerms"];
export type BookingResult =
  | { state: "confirmed"; booking: BookingConfirmation }
  | { state: "terms"; terms: BookingTerms; slotAvailable: boolean }
  | {
      state:
        | "slot"
        | "unavailable"
        | "changed"
        | "limited"
        | "conflict"
        | "canceled"
        | "invalid"
        | "error";
    };

export async function getPublicBookingAvailability(
  slug: string,
  selection: AvailabilitySelection,
  signal: AbortSignal,
): Promise<PublicAvailability> {
  const query = new URLSearchParams({
    service_id: selection.serviceId,
    professional_id: selection.professionalId,
    date: selection.date,
  });
  const result = await publicApiFetch<unknown>(
    `${publicBookingEndpoint(slug, "availability")}?${query}`,
    {
      cache: "no-store",
      signal: AbortSignal.any([signal, AbortSignal.timeout(6000)]),
    },
  );
  if (result.state === "error") {
    if (result.status === 403 && result.error.code === "schedule_unavailable") {
      return { state: "unavailable" };
    }
    if (result.status === 404 && result.error.code === "not_found") {
      return { state: "changed" };
    }
    return { state: "error" };
  }
  if (
    result.state === "success" &&
    result.status === 200 &&
    isRecord(result.data) &&
    result.data.date === selection.date &&
    typeof result.data.time_zone === "string" &&
    Array.isArray(result.data.slots) &&
    result.data.slots.every(isBookingSlot)
  ) {
    return result.data.time_zone === selection.timeZone
      ? { state: "ready", slots: result.data.slots }
      : { state: "changed" };
  }
  return { state: "error" };
}

export async function confirmPublicBooking(
  slug: string,
  input: BookingInput,
  signal: AbortSignal,
): Promise<BookingResult> {
  const result = await publicApiFetch<unknown>(
    publicBookingEndpoint(slug, "appointments"),
    {
      method: "POST",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
      signal: AbortSignal.any([signal, AbortSignal.timeout(12000)]),
    },
  );
  if (
    result.state === "success" &&
    result.status === 201 &&
    isConfirmation(result.data, input)
  ) {
    return { state: "confirmed", booking: result.data };
  }
  if (result.state !== "error") return { state: "error" };
  const { status, error } = result;
  const failure: unknown = error;
  if (status === 409) {
    if (
      error.code === "terms_changed" &&
      isRecord(failure) &&
      isBookingTerms(failure.current_terms) &&
      typeof failure.slot_available === "boolean"
    ) {
      return {
        state: "terms",
        terms: failure.current_terms,
        slotAvailable: failure.slot_available,
      };
    }
    if (error.code === "slot_unavailable") return { state: "slot" };
    if (error.code === "operation_conflict") return { state: "conflict" };
    if (error.code === "appointment_not_scheduled")
      return { state: "canceled" };
    if (error.code === "time_zone_changed") return { state: "changed" };
  }
  if (status === 404 && error.code === "not_found") return { state: "changed" };
  if (status === 403 && error.code === "schedule_unavailable")
    return { state: "unavailable" };
  if (status === 429 && error.code === "rate_limited")
    return { state: "limited" };
  if (status === 400 || status === 413) return { state: "invalid" };
  return { state: "error" };
}

export function isBookingTerms(value: unknown): value is BookingTerms {
  return (
    isRecord(value) &&
    typeof value.price_cents === "number" &&
    Number.isInteger(value.price_cents) &&
    value.price_cents >= OFFERING_LIMITS.priceCents.min &&
    value.price_cents <= OFFERING_LIMITS.priceCents.max &&
    typeof value.duration_minutes === "number" &&
    Number.isInteger(value.duration_minutes) &&
    value.duration_minutes >= OFFERING_LIMITS.durationMinutes.min &&
    value.duration_minutes <= OFFERING_LIMITS.durationMinutes.max
  );
}

function isConfirmation(
  value: unknown,
  input: BookingInput,
): value is BookingConfirmation {
  if (!isRecord(value)) return false;
  const { rescheduled } = value;
  return (
    typeof value.id === "string" &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(
      value.id,
    ) &&
    value.time_zone === input.time_zone &&
    typeof value.service_name === "string" &&
    value.service_name.trim() !== "" &&
    typeof value.professional_name === "string" &&
    value.professional_name.trim() !== "" &&
    typeof rescheduled === "boolean" &&
    isBookingTerms(value) &&
    isBookingSlot(value) &&
    (rescheduled ||
      (value.price_cents === input.expected_price_cents &&
        value.duration_minutes === input.expected_duration_minutes &&
        Date.parse(value.starts_at) === Date.parse(input.starts_at))) &&
    Date.parse(value.ends_at) - Date.parse(value.starts_at) ===
      value.duration_minutes * 60_000
  );
}
