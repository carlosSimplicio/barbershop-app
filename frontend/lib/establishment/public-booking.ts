import type { components } from "@/types/generated/api";

export type BookableService = components["schemas"]["PublicBookableService"];
export type BookingOptions =
  components["schemas"]["PublicBookingOptionsResponse"];
export type BookingSlot = components["schemas"]["PublicAvailabilitySlot"];
export type BookingCatalog =
  | { state: "ready"; options: BookingOptions; today: string }
  | { state: "unavailable" | "error" };

const secondsPerMinute = 60;
const minuteFormat = new Intl.NumberFormat("pt-BR", {
  style: "unit",
  unit: "minute",
  unitDisplay: "long",
});
const secondFormat = new Intl.NumberFormat("pt-BR", {
  style: "unit",
  unit: "second",
  unitDisplay: "long",
});

export function formatBookingWait(totalSeconds: number) {
  const minutes = Math.floor(totalSeconds / secondsPerMinute);
  const seconds = totalSeconds % secondsPerMinute;
  if (minutes === 0) return secondFormat.format(seconds);
  const duration = minuteFormat.format(minutes);
  return seconds === 0
    ? duration
    : `${duration} e ${secondFormat.format(seconds)}`;
}

export function publicBookingEndpoint(
  slug: string,
  resource:
    | "booking-options"
    | "availability"
    | "appointments"
    | "appointments/lookup"
    | "appointments/cancel"
    | "appointments/reschedule/options"
    | "appointments/reschedule/availability"
    | "appointments/reschedule",
): `/api/v1/${string}` {
  return `/api/v1/public/establishments/${encodeURIComponent(slug)}/${resource}`;
}

export function isBookingOptions(value: unknown): value is BookingOptions {
  return (
    isRecord(value) &&
    typeof value.time_zone === "string" &&
    Array.isArray(value.services) &&
    value.services.every(isBookableService)
  );
}

function isBookableService(value: unknown): value is BookableService {
  return (
    isRecord(value) &&
    isBookableIdentity(value) &&
    typeof value.price_cents === "number" &&
    Number.isSafeInteger(value.price_cents) &&
    value.price_cents >= 0 &&
    typeof value.duration_minutes === "number" &&
    Number.isSafeInteger(value.duration_minutes) &&
    value.duration_minutes > 0 &&
    Array.isArray(value.professionals) &&
    value.professionals.length > 0 &&
    value.professionals.every(isBookableIdentity)
  );
}

function isBookableIdentity(value: unknown) {
  return (
    isRecord(value) &&
    isBookingID(value.id) &&
    typeof value.name === "string" &&
    value.name.trim() !== ""
  );
}

export function isBookingID(value: unknown): value is string {
  return (
    typeof value === "string" &&
    /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(value)
  );
}

export function isBookingPhoneComplete(value: string): boolean {
  return /^\d{10,11}$/.test(value.replace(/\D/g, ""));
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

export function isBookingSlot(value: unknown): value is BookingSlot {
  return (
    isRecord(value) &&
    isBookingInstant(value.starts_at) &&
    isBookingInstant(value.ends_at) &&
    Date.parse(value.starts_at) < Date.parse(value.ends_at)
  );
}

export function isBookingDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const instant = new Date(`${value}T00:00:00Z`);
  return (
    Number.isFinite(instant.getTime()) &&
    instant.toISOString().slice(0, 10) === value
  );
}

export function isBookingInstant(value: unknown): value is string {
  return (
    typeof value === "string" &&
    /^\d{4}-\d{2}-\d{2}T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d{1,9})?Z$/.test(
      value,
    ) &&
    isBookingDate(value.slice(0, 10))
  );
}

export function bookingLocalDate(now: Date, timeZone: string): string {
  const parts = new Intl.DateTimeFormat("pt-BR", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone,
  }).formatToParts(now);
  const part = (type: Intl.DateTimeFormatPartTypes) =>
    parts.find((item) => item.type === type)?.value;
  return `${part("year")}-${part("month")}-${part("day")}`;
}

export function bookingTimeFormatter(timeZone: string) {
  return new Intl.DateTimeFormat("pt-BR", {
    hour: "2-digit",
    minute: "2-digit",
    timeZoneName: "longOffset",
    timeZone,
  });
}
