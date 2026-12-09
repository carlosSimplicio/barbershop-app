import { publicApiFetch } from "@/lib/api/transport";
import type { components } from "@/types/generated/api";

import { publicBookingEndpoint } from "./public-booking";

type CancellationInput =
  components["schemas"]["PublicAppointmentCancellationInput"];

export type AppointmentCancellationFailure =
  | {
      state:
        | "changed"
        | "deadline"
        | "schedule_unavailable"
        | "unavailable"
        | "error";
    }
  | { state: "limited"; retryAfterSeconds: number | undefined };

type CancellationOutcome =
  { state: "confirmed" } | AppointmentCancellationFailure;

const cancellationRequestTimeoutMs = 6000;

export async function cancelPublicAppointment(
  slug: string,
  input: CancellationInput,
  signal: AbortSignal,
): Promise<CancellationOutcome> {
  try {
    const result = await publicApiFetch<never>(
      publicBookingEndpoint(slug, "appointments/cancel"),
      {
        method: "POST",
        cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(input),
        signal: AbortSignal.any([
          signal,
          AbortSignal.timeout(cancellationRequestTimeoutMs),
        ]),
      },
    );
    if (result.state === "empty" && result.status === 204) {
      return { state: "confirmed" };
    }
    if (result.state !== "error") return { state: "error" };

    const { status, error } = result;
    if (status === 409 && error.code === "appointment_changed") {
      return { state: "changed" };
    }
    if (status === 409 && error.code === "cancellation_deadline_passed") {
      return { state: "deadline" };
    }
    if (status === 403 && error.code === "schedule_unavailable") {
      return { state: "schedule_unavailable" };
    }
    if (status === 404 && error.code === "not_found") {
      return { state: "unavailable" };
    }
    if (status === 429 && error.code === "rate_limited") {
      return { state: "limited", retryAfterSeconds: result.retryAfterSeconds };
    }
  } catch {
    // The user can retry explicitly if a response was lost.
  }
  return { state: "error" };
}
