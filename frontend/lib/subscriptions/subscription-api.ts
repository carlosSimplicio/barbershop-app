import { apiFetch } from "@/lib/api/client";
import type { components } from "@/types/generated/api";

type SubscriptionCatalog = components["schemas"]["SubscriptionCatalog"];
export type SubscriptionOption =
  components["schemas"]["SubscriptionCatalogOption"];
export type SubscriptionOverview =
  components["schemas"]["SubscriptionOverview"];
type SubscriptionPurchase = components["schemas"]["SubscriptionPurchase"];

export const subscriptionStatusLabels: Record<
  SubscriptionOverview["status"],
  string
> = {
  none: "Sem assinatura",
  active: "Assinatura ativa",
  cancellation_scheduled: "Cancelamento programado",
  renewal_pending: "Renovação pendente",
  declined: "Renovação recusada",
  expired: "Assinatura expirada",
};

export function readSubscription(signal: AbortSignal) {
  return apiFetch<SubscriptionOverview>("/api/v1/subscription", { signal });
}

export function readSubscriptionCatalog(signal: AbortSignal) {
  return apiFetch<SubscriptionCatalog>("/api/v1/subscription-plans", {
    signal,
  });
}

export function createSubscription(
  priceId: string,
  operationKey: string,
  signal: AbortSignal,
) {
  const input: components["schemas"]["SubscriptionPurchaseRequest"] = {
    price_id: priceId,
    operation_key: operationKey,
  };
  return apiFetch<SubscriptionPurchase>("/api/v1/subscriptions", {
    method: "POST",
    csrf: true,
    signal,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
}

export function updateAutoRenewal(
  subscriptionId: string,
  periodId: string,
  enabled: boolean,
  signal: AbortSignal,
) {
  const input: components["schemas"]["SubscriptionAutoRenewalRequest"] = {
    expected_period_id: periodId,
    auto_renew: enabled,
  };
  return apiFetch<SubscriptionOverview>(
    `/api/v1/subscriptions/${encodeURIComponent(subscriptionId)}/auto-renewal`,
    {
      method: "PUT",
      csrf: true,
      signal,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    },
  );
}

export function isConfirmedPurchase(
  value: unknown,
  option: SubscriptionOption,
): value is SubscriptionPurchase {
  return (
    isRecord(value) &&
    typeof value.subscription_id === "string" &&
    typeof value.period_id === "string" &&
    isPrice(value) &&
    value.price_id === option.price_id &&
    value.amount_cents === option.amount_cents &&
    value.interval_months === option.interval_months &&
    isTime(value.starts_at) &&
    isTime(value.ends_at)
  );
}

export function isSubscriptionOverview(
  value: unknown,
): value is SubscriptionOverview {
  if (
    !isRecord(value) ||
    typeof value.status !== "string" ||
    !Object.hasOwn(subscriptionStatusLabels, value.status) ||
    (value.billing_mode !== "simulated" && value.billing_mode !== "disabled") ||
    typeof value.can_subscribe !== "boolean" ||
    typeof value.can_cancel !== "boolean" ||
    typeof value.can_resume !== "boolean" ||
    typeof value.can_write !== "boolean" ||
    !isTimeZone(value.time_zone)
  )
    return false;
  const { trial, subscription } = value;
  return (
    (trial === null ||
      (isRecord(trial) &&
        (trial.status === "active" || trial.status === "expired") &&
        isTime(trial.starts_at) &&
        isTime(trial.ends_at))) &&
    (subscription === null ||
      (isRecord(subscription) &&
        typeof subscription.id === "string" &&
        typeof subscription.current_period_id === "string" &&
        isPrice(subscription) &&
        isTime(subscription.current_period_start) &&
        isTime(subscription.current_period_end) &&
        (subscription.next_renewal_at === null ||
          isTime(subscription.next_renewal_at)) &&
        typeof subscription.auto_renew === "boolean")) &&
    (value.status === "none") === (subscription === null)
  );
}

export function isSubscriptionCatalog(
  value: unknown,
): value is SubscriptionCatalog {
  return (
    isRecord(value) &&
    Array.isArray(value.options) &&
    value.options.every(
      (item: unknown) =>
        isRecord(item) &&
        typeof item.plan_id === "string" &&
        typeof item.plan_name === "string" &&
        isPrice(item),
    )
  );
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isPrice(value: Record<string, unknown>): boolean {
  return (
    typeof value.price_id === "string" &&
    value.currency === "BRL" &&
    typeof value.amount_cents === "number" &&
    Number.isSafeInteger(value.amount_cents) &&
    value.amount_cents > 0 &&
    typeof value.interval_months === "number" &&
    Number.isSafeInteger(value.interval_months) &&
    value.interval_months > 0
  );
}

function isTime(value: unknown): boolean {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

function isTimeZone(value: unknown): boolean {
  if (typeof value !== "string") return false;
  try {
    new Intl.DateTimeFormat("pt-BR", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}
