import { publicApiFetch } from "@/lib/api/transport";
import type { components } from "@/types/generated/api";

import {
  isBookingID,
  isBookingInstant,
  isRecord,
  publicBookingEndpoint,
} from "./public-booking";

type LookupInput = components["schemas"]["PublicAppointmentLookupInput"];
type LookupPage = components["schemas"]["PublicAppointmentLookupResponse"];
type LookupItem = components["schemas"]["PublicAppointmentLookupItem"];

export type ReadyAppointmentLookup = {
  state: "ready";
  page: LookupPage;
  dateFormat: Intl.DateTimeFormat;
};

export type AppointmentLookupResult =
  ReadyAppointmentLookup | { state: "limited" | "error" };

const lookupPageSize = 20;

export async function lookupPublicAppointments(
  slug: string,
  input: LookupInput,
  signal: AbortSignal,
): Promise<AppointmentLookupResult> {
  try {
    const result = await publicApiFetch<unknown>(
      publicBookingEndpoint(slug, "appointments/lookup"),
      {
        method: "POST",
        cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(input),
        signal: AbortSignal.any([signal, AbortSignal.timeout(6000)]),
      },
    );
    if (
      result.state === "success" &&
      result.status === 200 &&
      isLookupPage(result.data)
    ) {
      const dateFormat = new Intl.DateTimeFormat("pt-BR", {
        timeZone: result.data.time_zone,
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
        timeZoneName: "longOffset",
      });
      return { state: "ready", page: result.data, dateFormat };
    }
    if (
      result.state === "error" &&
      result.status === 429 &&
      result.error.code === "rate_limited"
    ) {
      return { state: "limited" };
    }
  } catch {
    // Network errors and an unsupported time zone both leave the form usable.
  }
  return { state: "error" };
}

function isLookupPage(value: unknown): value is LookupPage {
  return (
    isRecord(value) &&
    typeof value.time_zone === "string" &&
    Array.isArray(value.appointments) &&
    value.appointments.length <= lookupPageSize &&
    value.appointments.every(isLookupItem) &&
    (value.next_cursor === undefined ||
      (typeof value.next_cursor === "string" && value.next_cursor.length > 0))
  );
}

function isLookupItem(value: unknown): value is LookupItem {
  return (
    isRecord(value) &&
    isBookingID(value.id) &&
    typeof value.version === "string" &&
    value.version !== "" &&
    typeof value.service_name === "string" &&
    typeof value.professional_name === "string" &&
    isBookingInstant(value.starts_at)
  );
}
