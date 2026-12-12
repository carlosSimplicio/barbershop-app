import { useRouter } from "next/navigation";
import { useEffect, useEffectEvent } from "react";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import type { ApiResult } from "@/lib/api/client";

type FinancialReadOptions<Query> = {
  /** Reads again whenever its identity changes, even with equal values. */
  query: Query;
  /** Must keep the same identity between renders. */
  request: (query: Query, signal: AbortSignal) => Promise<ApiResult<unknown>>;
  /** Receives the body of a 200, which the view still has to validate. */
  onResponse: (data: unknown) => void;
  onError: () => void;
  /** Runs when the session can no longer show the protected content. */
  onUnauthorized: () => void;
};

/**
 * Coordinates the reads of a financial view: a new query or leaving the page cancels the previous
 * read, whose response is ignored, and a refused session withdraws the content.
 */
export function useFinancialRead<Query>({
  query,
  request,
  onResponse,
  onError,
  onUnauthorized,
}: FinancialReadOptions<Query>) {
  const router = useRouter();
  const { reload } = useAuthSession();

  const handleResult = useEffectEvent((result: ApiResult<unknown>) => {
    if (result.status === 401) {
      onUnauthorized();
      return;
    }
    if (
      result.state === "error" &&
      result.error.code === "password_change_required"
    ) {
      onUnauthorized();
      void reload();
      router.replace("/testes");
      return;
    }
    if (result.state === "success" && result.status === 200) {
      onResponse(result.data);
      return;
    }
    onError();
  });
  const handleFailure = useEffectEvent(() => onError());

  useEffect(() => {
    const controller = new AbortController();
    void request(query, controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) handleResult(result);
      })
      .catch(() => {
        if (!controller.signal.aborted) handleFailure();
      });
    return () => controller.abort();
  }, [query, request]);
}
