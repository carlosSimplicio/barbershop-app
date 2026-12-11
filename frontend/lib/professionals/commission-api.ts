import { apiFetch } from "@/lib/api/client";
import type { components } from "@/types/generated/api";

export type CommissionRule = components["schemas"]["CommissionRule"];
export type DefaultCommission =
  components["schemas"]["DefaultCommissionResponse"];
type DefaultCommissionRequest =
  components["schemas"]["DefaultCommissionRequest"];

export function getDefaultCommission(
  professionalId: string,
  signal?: AbortSignal,
) {
  return apiFetch<DefaultCommission>(
    `/api/v1/professionals/${encodeURIComponent(professionalId)}/commission`,
    { signal, cache: "no-store" },
  );
}

export function setDefaultCommission(
  professionalId: string,
  request: DefaultCommissionRequest,
  signal?: AbortSignal,
) {
  return apiFetch<DefaultCommission>(
    `/api/v1/professionals/${encodeURIComponent(professionalId)}/commission`,
    {
      method: "PUT",
      csrf: true,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(request),
      signal,
    },
  );
}
