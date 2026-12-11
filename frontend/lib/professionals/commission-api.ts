import { apiFetch } from "@/lib/api/client";
import type { components } from "@/types/generated/api";

export type CommissionRule = components["schemas"]["CommissionRule"];
export type DefaultCommission =
  components["schemas"]["DefaultCommissionResponse"];
export type ServiceCommission =
  components["schemas"]["ProfessionalServiceCommissionResponse"];
type DefaultCommissionRequest =
  components["schemas"]["DefaultCommissionRequest"];
type ServiceCommissionRequest =
  components["schemas"]["ProfessionalServiceCommissionRequest"];

function commissionPath(
  professionalId: string,
  serviceId?: string,
): `/api/v1/${string}` {
  const professional =
    `/api/v1/professionals/${encodeURIComponent(professionalId)}` as const;
  return serviceId === undefined
    ? `${professional}/commission`
    : `${professional}/services/${encodeURIComponent(serviceId)}/commission`;
}

export function getDefaultCommission(
  professionalId: string,
  signal?: AbortSignal,
) {
  return apiFetch<DefaultCommission>(commissionPath(professionalId), {
    signal,
    cache: "no-store",
  });
}

export function getServiceCommission(
  professionalId: string,
  serviceId: string,
  signal?: AbortSignal,
) {
  return apiFetch<ServiceCommission>(
    commissionPath(professionalId, serviceId),
    { signal, cache: "no-store" },
  );
}

export function setDefaultCommission(
  professionalId: string,
  request: DefaultCommissionRequest,
  signal?: AbortSignal,
) {
  return saveCommission<DefaultCommission>(
    commissionPath(professionalId),
    request,
    signal,
  );
}

export function setServiceCommission(
  professionalId: string,
  serviceId: string,
  request: ServiceCommissionRequest,
  signal?: AbortSignal,
) {
  return saveCommission<ServiceCommission>(
    commissionPath(professionalId, serviceId),
    request,
    signal,
  );
}

function saveCommission<Configuration>(
  path: `/api/v1/${string}`,
  request: ServiceCommissionRequest,
  signal?: AbortSignal,
) {
  return apiFetch<Configuration>(path, {
    method: "PUT",
    csrf: true,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(request),
    signal,
  });
}
