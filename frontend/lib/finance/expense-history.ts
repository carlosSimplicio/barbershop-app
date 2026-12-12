import { apiFetch } from "@/lib/api/client";
import { DEFAULT_PAGE_SIZE } from "@/lib/api/pagination";
import { isAgendaTimeZone } from "@/lib/appointments/agenda-display";
import { formatOfferingPrice } from "@/lib/catalog/money";
import { isBookingInstant, isRecord } from "@/lib/establishment/public-booking";
import type { components } from "@/types/generated/api";

import { hasExpenseValues, isText, type ExpenseStatus } from "./expenses";
import { civilDateLabel } from "./period";

export type ExpenseHistoryPage =
  components["schemas"]["ExpenseHistoryResponse"];
export type ExpenseHistoryItem = components["schemas"]["ExpenseHistoryItem"];
type ExpenseHistoryValues = components["schemas"]["ExpenseHistoryValues"];

const statusLabels: Record<ExpenseStatus, string> = {
  planned: "Prevista",
  paid: "Paga",
  canceled: "Cancelada",
};

const missingDate = "sem data";

export const expenseHistoryTitles: Record<ExpenseHistoryItem["kind"], string> =
  {
    created: "Despesa cadastrada",
    edited: "Despesa editada",
    paid: "Despesa paga",
    payment_reverted: "Pagamento desfeito",
    canceled: "Despesa cancelada",
  };

export function listExpenseHistory(
  id: string,
  offset: number,
  signal: AbortSignal,
) {
  const parameters = new URLSearchParams({
    limit: String(DEFAULT_PAGE_SIZE),
    offset: String(offset),
  });
  return apiFetch<ExpenseHistoryPage>(
    `/api/v1/expenses/${encodeURIComponent(id)}/history?${parameters}`,
    { signal },
  );
}

/** A registration lists its initial values. Any other change lists only what it modified. */
export function describeExpenseChange({ before, after }: ExpenseHistoryItem) {
  const current = describeValues(after);
  if (!before)
    return current
      .filter(({ key }) => key !== "")
      .map(({ label, text }) => `${label}: ${text}`);
  const previous = describeValues(before);
  return current.flatMap(({ label, key, text }, index) =>
    previous[index].key === key
      ? []
      : [`${label}: ${previous[index].text} → ${text}`],
  );
}

/**
 * The key tells values apart when their texts match, such as two categories with one name.
 * It is empty when there is no value.
 */
function describeValues(values: ExpenseHistoryValues) {
  const entry = (label: string, text: string, key = text) => ({
    label,
    text,
    key,
  });
  return [
    entry("Situação", statusLabels[values.status]),
    entry("Descrição", values.description),
    entry("Categoria", values.category.name, values.category.id),
    entry("Valor", formatOfferingPrice(values.amount_cents)),
    entry("Data prevista", civilDateLabel(values.planned_date)),
    entry(
      "Data do pagamento",
      values.paid_date ? civilDateLabel(values.paid_date) : missingDate,
      values.paid_date ?? "",
    ),
  ];
}

export function isExpenseHistoryPage(
  value: unknown,
  id: string,
  offset: number,
): value is ExpenseHistoryPage {
  return (
    isRecord(value) &&
    value.expense_id === id &&
    isAgendaTimeZone(value.time_zone) &&
    value.limit === DEFAULT_PAGE_SIZE &&
    value.offset === offset &&
    typeof value.has_more === "boolean" &&
    Array.isArray(value.items) &&
    value.items.length <= DEFAULT_PAGE_SIZE &&
    value.items.every(isExpenseHistoryItem)
  );
}

function isExpenseHistoryItem(value: unknown): value is ExpenseHistoryItem {
  if (
    !isRecord(value) ||
    !isText(value.id) ||
    !isBookingInstant(value.changed_at) ||
    !isRecord(value.actor) ||
    value.actor.source !== "staff" ||
    value.actor.role !== "owner" ||
    !isHistoryValues(value.after)
  )
    return false;
  switch (value.kind) {
    case "created":
      return value.before === undefined;
    case "edited":
    case "paid":
      return isHistoryValues(value.before);
    case "payment_reverted":
    case "canceled":
      return isHistoryValues(value.before) && isText(value.reason);
    default:
      return false;
  }
}

function isHistoryValues(value: unknown): value is ExpenseHistoryValues {
  return (
    isRecord(value) &&
    hasExpenseValues(value) &&
    typeof value.status === "string" &&
    Object.hasOwn(statusLabels, value.status)
  );
}
