import type { ReactNode } from "react";

import { RecordSummary, type RecordSummaryProps } from "@/components/ui";
import { agendaInstantLabel } from "@/lib/appointments/agenda-display";
import { formatOfferingPrice } from "@/lib/catalog/money";
import type { Expense } from "@/lib/finance/expenses";
import { civilDateLabel, type FinancialPeriod } from "@/lib/finance/period";

export function ExpenseSummary({
  expense,
  timeZone,
  actions,
}: {
  expense: Expense;
  timeZone: string;
  actions?: ReactNode;
}) {
  return (
    <RecordSummary
      title={expense.description}
      status={expenseBadge(expense)}
      actions={actions}
    >
      <span>{formatOfferingPrice(expense.amount_cents)}</span>
      <span>
        {expense.category.name}
        {expense.category.active ? "" : " (inativa)"}
      </span>
      {expense.paid_date ? (
        <span>
          Paga em{" "}
          <time dateTime={expense.paid_date}>
            {civilDateLabel(expense.paid_date)}
          </time>
        </span>
      ) : null}
      <span>
        Prevista para{" "}
        <time dateTime={expense.planned_date}>
          {civilDateLabel(expense.planned_date)}
        </time>
      </span>
      {expense.canceled_at ? (
        <>
          <span>
            Cancelada em{" "}
            <time dateTime={expense.canceled_at}>
              {agendaInstantLabel(expense.canceled_at, timeZone)}
            </time>
          </span>
          <span>Justificativa: {expense.cancellation_reason}</span>
        </>
      ) : null}
    </RecordSummary>
  );
}

function expenseBadge(expense: Expense): RecordSummaryProps["status"] {
  if (expense.overdue) return { label: "Atrasada", tone: "danger" };
  switch (expense.status) {
    case "planned":
      return { label: "Prevista" };
    case "paid":
      return { label: "Paga", tone: "success" };
    case "canceled":
      return { label: "Cancelada" };
  }
}

/** Confirms a payment and says how to find it when the consulted period leaves it out. */
export function paidDescription(paidDate: string, period?: FinancialPeriod) {
  const date = civilDateLabel(paidDate);
  return period && (paidDate < period.start || paidDate > period.end)
    ? `Paga em ${date}, fora do período consultado. Altere o período para encontrá-la.`
    : `Paga em ${date}.`;
}
