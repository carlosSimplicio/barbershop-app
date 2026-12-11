import { useEffect, useEffectEvent, useMemo, useState } from "react";
import type { ApiResult } from "@/lib/api/client";
import type { components } from "@/types/generated/api";

type DeactivationImpact = components["schemas"]["DeactivationImpactResponse"];

type ImpactReader = (
  id: string,
  signal: AbortSignal,
) => Promise<ApiResult<DeactivationImpact>>;

export type ImpactState =
  { status: "loading" | "error" } | { status: "success"; count: number };

type ImpactQuery = {
  id: string | undefined;
  attempt: number;
};

type ImpactResult = {
  query: ImpactQuery;
  state: ImpactState;
};

export function useDeactivationImpact(
  id: string | undefined,
  read: ImpactReader,
  onUnauthorized: () => void,
) {
  const [attempt, setAttempt] = useState(0);
  const [result, setResult] = useState<ImpactResult>();
  const sessionRefused = useEffectEvent(onUnauthorized);
  const query = useMemo(() => ({ id, attempt }), [id, attempt]);

  useEffect(() => {
    if (query.id === undefined) return;
    const controller = new AbortController();
    function showFailure() {
      if (!controller.signal.aborted) {
        setResult({ query, state: { status: "error" } });
      }
    }
    void read(query.id, controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        if (
          response.status === 401 ||
          (response.state === "error" &&
            response.error.code === "password_change_required")
        ) {
          sessionRefused();
          return;
        }
        const count =
          response.state === "success" && response.status === 200
            ? response.data?.affected_count
            : undefined;
        if (
          typeof count === "number" &&
          Number.isSafeInteger(count) &&
          count >= 0
        ) {
          setResult({ query, state: { status: "success", count } });
        } else {
          showFailure();
        }
      })
      .catch(showFailure);
    return () => controller.abort();
  }, [query, read]);

  const state: ImpactState =
    result?.query === query ? result.state : { status: "loading" };
  return { state, retry: () => setAttempt((current) => current + 1) };
}
