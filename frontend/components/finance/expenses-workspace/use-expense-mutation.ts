import { useState } from "react";

import type { ApiResult } from "@/lib/api/client";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";

/** Answers that change the whole page instead of one form. */
export type ExpenseAccessCallbacks = {
  onReadOnly: () => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
};

/** A refusal keeps its code and field messages. Anything outside the contract has no code. */
export type ExpenseFailure = {
  code?: string;
  fields: Record<string, string>;
};

/** Sends one change at a time and classifies the answer. Nothing is repeated automatically. */
export function useExpenseMutation({
  onReadOnly,
  onSessionRefused,
}: ExpenseAccessCallbacks) {
  const [failure, setFailure] = useState<ExpenseFailure>();
  const { begin, submitting, isPending } = useMutationRequest();

  /**
   * Accept applies the confirmed data, or returns false if it does not match the request.
   * Resolves with the failure the form must show, if any.
   */
  async function submit<Confirmation>(
    send: (signal: AbortSignal) => Promise<ApiResult<Confirmation>>,
    accept: (confirmation: Confirmation) => boolean,
  ): Promise<ExpenseFailure | undefined> {
    function fail(next: ExpenseFailure) {
      setFailure(next);
      return next;
    }
    const request = begin();
    if (!request) return;
    setFailure(undefined);
    try {
      const result = await send(request.signal);
      if (request.signal.aborted) return;
      const code = result.state === "error" ? result.error.code : undefined;
      if (result.status === 401 || code === "password_change_required") {
        onSessionRefused(result.status !== 401);
      } else if (code === "read_only") {
        onReadOnly();
      } else if (result.state === "error") {
        return fail({
          // Neither a server error nor an unreadable answer, even a successful one, says if the change was stored.
          code:
            result.status < 500 && code !== "unexpected_response"
              ? code
              : undefined,
          fields: Object.fromEntries(
            (result.error.fields ?? []).map((item) => [
              item.field,
              item.message,
            ]),
          ),
        });
      } else if (result.state !== "success" || !accept(result.data)) {
        return fail({ fields: {} });
      }
    } catch {
      if (!request.signal.aborted) return fail({ fields: {} });
    } finally {
      request.finish();
    }
  }

  return {
    failure,
    submitting,
    isPending,
    submit,
    clearFailure: () => setFailure(undefined),
  };
}
