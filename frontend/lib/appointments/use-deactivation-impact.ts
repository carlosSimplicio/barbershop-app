import { useEffect, useEffectEvent, useState } from "react";
import type { ApiResult } from "@/lib/api/client";
import type { components } from "@/types/generated/api";

type DeactivationImpact = components["schemas"]["DeactivationImpactResponse"];

type ImpactReader = (
  id: string,
  signal: AbortSignal,
) => Promise<ApiResult<DeactivationImpact>>;

export type ImpactState =
  { status: "loading" | "error" } | { status: "success"; count: number };

type ImpactResult = {
  id: string;
  attempt: number;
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

  useEffect(() => {
    if (id === undefined) return;
    const targetId = id;
    const controller = new AbortController();
    function showFailure() {
      if (!controller.signal.aborted) {
        setResult({ id: targetId, attempt, state: { status: "error" } });
      }
    }
    void read(id, controller.signal)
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
          setResult({ id, attempt, state: { status: "success", count } });
        } else {
          showFailure();
        }
      })
      .catch(showFailure);
    return () => controller.abort();
  }, [id, attempt, read]);

  const state: ImpactState =
    result && result.id === id && result.attempt === attempt
      ? result.state
      : { status: "loading" };
  return { state, retry: () => setAttempt((current) => current + 1) };
}
