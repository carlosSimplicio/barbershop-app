"use client";

import { useEffect, useRef, useState } from "react";
import type { FormEvent, RefObject } from "react";

import {
  Button,
  Feedback,
  Modal,
  ModalActions,
  TextareaField,
  TextField,
} from "@/components/ui";
import { isBookingDate } from "@/lib/establishment/public-booking";
import { expenseFormMessages } from "@/lib/finance/expense-form";
import {
  cancelExpense,
  isExpenseConfirmation,
  payExpense,
  revertExpensePayment,
  type Expense,
} from "@/lib/finance/expenses";
import type { FinancialPeriod } from "@/lib/finance/period";

import { paidDescription } from "./expense-summary";
import styles from "./expenses-workspace.module.css";
import {
  useExpenseMutation,
  type ExpenseAccessCallbacks,
} from "./use-expense-mutation";

export type ExpenseChangeKind = "payment" | "payment-reversal" | "cancellation";

type ExpenseChangeDialogProps = ExpenseAccessCallbacks & {
  kind: ExpenseChangeKind;
  expense: Expense;
  today: string;
  /** Period the list of paid expenses shows. */
  paidPeriod?: FinancialPeriod;
  readOnly: boolean;
  triggerRef: RefObject<HTMLElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onRefreshList: () => void;
  onClose: () => void;
};

const texts: Record<
  ExpenseChangeKind,
  { title: string; success: string; error: string }
> = {
  payment: {
    title: "Marcar como paga",
    success: "Despesa paga",
    error: "Não foi possível marcar como paga",
  },
  "payment-reversal": {
    title: "Desfazer pagamento",
    success: "Pagamento desfeito",
    error: "Não foi possível desfazer o pagamento",
  },
  cancellation: {
    title: "Cancelar despesa",
    success: "Despesa cancelada",
    error: "Não foi possível cancelar a despesa",
  },
};

const reasonMessage = "Informe uma justificativa.";

/** Confirms the changes of state. A payment asks for its date, and the others for a reason. */
export function ExpenseChangeDialog({
  kind,
  expense,
  today,
  paidPeriod,
  readOnly,
  triggerRef,
  fallbackFocusRef,
  onRefreshList,
  onClose,
  onReadOnly,
  onSessionRefused,
}: ExpenseChangeDialogProps) {
  const [paidDate, setPaidDate] = useState(today);
  const [reason, setReason] = useState("");
  const [invalid, setInvalid] = useState(false);
  const [saved, setSaved] = useState<Expense>();
  // Outlives the error message, which disappears when the field changes.
  const [uncertain, setUncertain] = useState(false);
  const { failure, submitting, submit, clearFailure } = useExpenseMutation({
    onReadOnly,
    onSessionRefused,
  });
  const { title, success, error } = texts[kind];
  const disabled = submitting || readOnly;
  const stale =
    failure?.code === "expense_changed" || failure?.code === "not_found";
  const fieldError =
    kind === "payment"
      ? invalid
        ? expenseFormMessages.paidDate
        : failure?.fields.paid_date
      : invalid
        ? reasonMessage
        : failure?.fields.reason;

  const formRef = useRef<HTMLFormElement>(null);
  const refusedField = failure !== undefined && fieldError !== undefined;

  useEffect(() => {
    // The field is disabled, and cannot take the focus, until the request ends.
    if (refusedField && !submitting) focusField(formRef.current);
  }, [refusedField, submitting]);

  function close() {
    if (submitting) return;
    // A change that may have been applied only appears after a new read.
    if (uncertain) onRefreshList();
    onClose();
  }

  function edited() {
    setInvalid(false);
    clearFailure();
  }

  async function confirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (disabled || stale) return;
    clearFailure();
    const { id, version } = expense;
    const trimmedReason = reason.trim();
    const valid =
      kind === "payment" ? isBookingDate(paidDate) : trimmedReason !== "";
    setInvalid(!valid);
    if (!valid) {
      focusField(event.currentTarget);
      return;
    }
    const refused = await submit(
      (signal) => {
        switch (kind) {
          case "payment":
            return payExpense(id, { version, paid_date: paidDate }, signal);
          case "payment-reversal":
            return revertExpensePayment(
              id,
              { version, reason: trimmedReason },
              signal,
            );
          case "cancellation":
            return cancelExpense(
              id,
              { version, reason: trimmedReason },
              signal,
            );
        }
      },
      (confirmation) => {
        if (
          !isExpenseConfirmation(confirmation) ||
          confirmation.expense.id !== id
        )
          return false;
        setSaved(confirmation.expense);
        setUncertain(false);
        onRefreshList();
        return true;
      },
    );
    if (refused && refused.code === undefined) setUncertain(true);
  }

  return (
    <Modal
      open
      title={title}
      description={expense.description}
      onClose={close}
      closeDisabled={submitting}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      {saved ? (
        <>
          <Feedback variant="success" title={success}>
            {savedDescription(kind, saved, paidPeriod)}
          </Feedback>
          <ModalActions>
            <Button variant="secondary" onClick={close}>
              Fechar
            </Button>
          </ModalActions>
        </>
      ) : (
        <form
          ref={formRef}
          noValidate
          className={styles.inlineForm}
          onSubmit={(event) => void confirm(event)}
        >
          {kind === "cancellation" ? (
            <Feedback variant="warning" title="O cancelamento é definitivo">
              A despesa não poderá ser reativada nem editada. O histórico será
              mantido.
            </Feedback>
          ) : null}
          {kind === "payment" ? (
            <TextField
              label="Data do pagamento"
              type="date"
              value={paidDate}
              disabled={disabled}
              error={fieldError}
              onChange={(event) => {
                setPaidDate(event.currentTarget.value);
                edited();
              }}
            />
          ) : (
            <TextareaField
              label="Justificativa"
              hint="Fica registrada no histórico da despesa."
              value={reason}
              disabled={disabled}
              error={fieldError}
              onChange={(event) => {
                setReason(event.currentTarget.value);
                edited();
              }}
            />
          )}
          {readOnly ? (
            <Feedback variant="warning" title="Modo somente leitura">
              O acesso do estabelecimento está expirado.
            </Feedback>
          ) : null}
          {stale ? (
            <Feedback
              variant="warning"
              title="A despesa mudou"
              action={
                <Button
                  variant="secondary"
                  onClick={() => {
                    onRefreshList();
                    onClose();
                  }}
                >
                  Atualizar lista
                </Button>
              }
            >
              Atualize a lista para conferir os dados atuais.
            </Feedback>
          ) : failure && !fieldError ? (
            <Feedback variant="error" title={error}>
              Confira os dados e tente novamente.
            </Feedback>
          ) : null}
          <ModalActions>
            <Button variant="secondary" disabled={submitting} onClick={close}>
              Voltar
            </Button>
            <Button type="submit" disabled={disabled || stale}>
              {submitting ? "Confirmando…" : "Confirmar"}
            </Button>
          </ModalActions>
        </form>
      )}
    </Modal>
  );
}

function focusField(form: HTMLFormElement | null) {
  form?.querySelector<HTMLElement>("input, textarea")?.focus();
}

function savedDescription(
  kind: ExpenseChangeKind,
  expense: Expense,
  period?: FinancialPeriod,
) {
  switch (kind) {
    case "payment":
      return expense.paid_date
        ? paidDescription(expense.paid_date, period)
        : "Consulte a situação atual na lista.";
    case "payment-reversal":
      return "A despesa voltou para “Previstas”.";
    case "cancellation":
      return "A despesa continua disponível em “Canceladas”.";
  }
}
