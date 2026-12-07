import { publicApiFetch } from "@/lib/api/transport";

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
