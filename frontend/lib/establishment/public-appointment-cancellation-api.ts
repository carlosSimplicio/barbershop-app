import { publicApiFetch } from "@/lib/api/transport";
import type { components } from "@/types/generated/api";

import { publicBookingEndpoint } from "./public-booking";

type CancellationInput =
  components["schemas"]["PublicAppointmentCancellationInput"];

export type AppointmentCancellationFailure =
  "deadline" | "schedule_unavailable" | "unavailable" | "limited" | "error";

const cancellationRequestTimeoutMs = 6000;

export async function cancelPublicAppointment(
  slug: string,
  input: CancellationInput,
  signal: AbortSignal,
): Promise<"confirmed" | AppointmentCancellationFailure> {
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
    if (result.state === "empty" && result.status === 204) return "confirmed";
    if (result.state !== "error") return "error";

    const { status, error } = result;
    if (status === 409 && error.code === "cancellation_deadline_passed") {
      return "deadline";
    }
    if (status === 403 && error.code === "schedule_unavailable") {
      return "schedule_unavailable";
    }
    if (status === 404 && error.code === "not_found") return "unavailable";
    if (status === 429 && error.code === "rate_limited") return "limited";
  } catch {
    // The user can retry explicitly if a response was lost.
  }
  return "error";
}
