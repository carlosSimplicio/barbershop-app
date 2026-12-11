import { useState } from "react";

import type { ApiResult } from "@/lib/api/client";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";

type AgendaChangeOutcome =
  "error" | "stale" | "not-started" | "slot-unavailable" | "confirmed";

export type AgendaChange = ReturnType<typeof useAgendaChange>;

type AgendaChangeCallbacks = {
  onReadOnly: () => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
};

const refusalOutcomes = new Map<string, AgendaChangeOutcome>([
  ["appointment_not_started", "not-started"],
  ["slot_unavailable", "slot-unavailable"],
  ["appointment_not_found", "stale"],
  ["appointment_changed", "stale"],
  ["walk_in_not_found", "stale"],
  ["walk_in_changed", "stale"],
]);

/** Sends one change at a time to an agenda record and classifies the answer. */
export function useAgendaChange({
  onReadOnly,
  onSessionRefused,
}: AgendaChangeCallbacks) {
  const [outcome, setOutcome] = useState<AgendaChangeOutcome>();
  const { begin, submitting, isPending } = useMutationRequest();

  /** Accept applies the confirmed data, or returns false if it does not match the request. */
  async function submit<Confirmation>(
    send: (signal: AbortSignal) => Promise<ApiResult<Confirmation>>,
    accept: (confirmation: Confirmation) => boolean,
  ) {
    const request = begin();
    if (!request) return;
    try {
      setOutcome(undefined);
      const result = await send(request.signal);
      if (request.signal.aborted) return;
      if (
        result.status === 401 ||
        (result.state === "error" &&
          result.error.code === "password_change_required")
      ) {
        onSessionRefused(result.status !== 401);
        return;
      }
      if (result.state === "error") {
        if (result.error.code === "read_only") onReadOnly();
        else setOutcome(refusalOutcomes.get(result.error.code) ?? "error");
        return;
      }
      const confirmed =
        result.state === "success" &&
        result.status === 200 &&
        accept(result.data);
      setOutcome(confirmed ? "confirmed" : "error");
    } catch {
      if (!request.signal.aborted) setOutcome("error");
    } finally {
      request.finish();
    }
  }

  return {
    outcome,
    submitting,
    isPending,
    submit,
    clearOutcome: () => setOutcome(undefined),
  };
}
