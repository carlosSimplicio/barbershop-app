"use client";

import { useEffect, useRef, useState } from "react";
import type { FormEvent, RefObject } from "react";

import {
  Button,
  CheckboxField,
  Feedback,
  Modal,
  ModalActions,
  SelectField,
  TextField,
} from "@/components/ui";
import {
  draftFromExpense,
  expenseFormFields,
  newExpenseDraft,
  parseExpenseDraft,
  plannedDateOf,
  type ExpenseDraft,
  type ExpenseFormErrors,
} from "@/lib/finance/expense-form";
import {
  createExpense,
  isExpenseConfirmation,
  updateExpense,
  type Expense,
  type ExpenseStatus,
} from "@/lib/finance/expenses";
import { civilDateLabel, type FinancialPeriod } from "@/lib/finance/period";

import { paidDescription } from "./expense-summary";
import styles from "./expenses-workspace.module.css";
import { useExpenseCategories } from "./use-expense-categories";
import {
  useExpenseMutation,
  type ExpenseAccessCallbacks,
} from "./use-expense-mutation";

/**
 * The key of every attempt, by the data sent. Any of them may have been registered,
 * so sending the same data again must reuse its key even after other data was tried.
 */
type AttemptKeys = Readonly<Record<string, string>>;
type CreationRequest = Parameters<typeof createExpense>[0];

/** A draft whose last attempt may have been registered, with the keys that recover it. */
export type PendingExpense = {
  draft: ExpenseDraft;
  request: CreationRequest;
  keys: AttemptKeys;
};

type ExpenseFormModalProps = ExpenseAccessCallbacks & {
  /** Absent when a new expense is registered. */
  expense?: Expense;
  /** Restores a draft whose outcome is unknown, so a repetition reuses its key. */
  pending?: PendingExpense;
  today: string;
  timeZone: string;
  /** Period the list of paid expenses shows. */
  paidPeriod?: FinancialPeriod;
  readOnly: boolean;
  triggerRef: RefObject<HTMLElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onPending: (pending: PendingExpense | undefined) => void;
  onSaved: (expense: Expense) => void;
  /** A status shows its list instead of the current one. */
  onRefreshList: (status?: ExpenseStatus) => void;
  onClose: () => void;
};

export function ExpenseFormModal({
  expense,
  pending,
  today,
  timeZone,
  paidPeriod,
  readOnly,
  triggerRef,
  fallbackFocusRef,
  onPending,
  onSaved,
  onRefreshList,
  onClose,
  onReadOnly,
  onSessionRefused,
}: ExpenseFormModalProps) {
  const [draft, setDraft] = useState<ExpenseDraft>(
    () =>
      pending?.draft ??
      (expense ? draftFromExpense(expense) : newExpenseDraft(today)),
  );
  const [keys, setKeys] = useState<AttemptKeys>(pending?.keys ?? {});
  // Outlives the error message, which disappears when the draft changes.
  const [uncertain, setUncertain] = useState<ExpenseStatus>();
  const [errors, setErrors] = useState<ExpenseFormErrors>({});
  const [saved, setSaved] = useState<Expense>();
  const formRef = useRef<HTMLFormElement>(null);
  const focusError = useRef(false);
  const { read, reload } = useExpenseCategories(onSessionRefused, onReadOnly);
  const { failure, submitting, submit, clearFailure } = useExpenseMutation({
    onReadOnly,
    onSessionRefused,
  });
  const disabled = submitting || readOnly;
  const fieldErrors: ExpenseFormErrors = { ...errors, ...failure?.fields };
  // A refusal of something the form does not show is presented as a general failure.
  const refusedField = expenseFormFields.some((field) => fieldErrors[field]);
  const stale =
    failure?.code === "expense_changed" || failure?.code === "not_found";

  // An expense can keep its deactivated category, but not change to another one.
  const current = expense?.category;
  const categories = read.status === "success" ? read.categories : [];
  const options = categories.filter((category) => category.active);
  if (current && !options.some((category) => category.id === current.id))
    options.unshift(current);
  const categoryId = options.some(
    (category) => category.id === draft.categoryId,
  )
    ? draft.categoryId
    : "";

  useEffect(() => {
    // The fields are disabled, and cannot take the focus, until the request ends.
    if (submitting || !focusError.current || !refusedField) return;
    focusError.current = false;
    formRef.current
      ?.querySelector<HTMLElement>('[aria-invalid="true"]')
      ?.focus();
  }, [submitting, refusedField, errors]);

  function change(
    field: keyof ExpenseFormErrors | undefined,
    values: Partial<ExpenseDraft>,
  ) {
    setDraft((previous) => ({ ...previous, ...values }));
    if (field) setErrors((previous) => ({ ...previous, [field]: undefined }));
    clearFailure();
  }

  function close() {
    if (submitting) return;
    // An expense that may exist only appears after a new read.
    if (uncertain) onRefreshList(expense ? undefined : uncertain);
    onClose();
  }

  function accept(confirmation: unknown) {
    if (!isExpenseConfirmation(confirmation)) return false;
    if (expense && confirmation.expense.id !== expense.id) return false;
    setSaved(confirmation.expense);
    setUncertain(undefined);
    onPending(undefined);
    onSaved(confirmation.expense);
    return true;
  }

  async function submitCreation(
    request: CreationRequest,
    attemptedDraft: ExpenseDraft,
    attemptKeys: AttemptKeys,
  ) {
    const refused = await submit(
      (signal) => createExpense(request, signal),
      accept,
    );
    if (!refused) return;
    if (refused.code === undefined) {
      setUncertain(request.status);
      onPending({ draft: attemptedDraft, request, keys: attemptKeys });
    }
    // Only a new page brings the current zone. The draft stays to be checked.
    if (refused.code === "time_zone_changed") onRefreshList();
    if (refused.fields.category_id) reload();
  }

  function retryCreation() {
    if (!pending || disabled || read.status === "loading") return;
    setDraft(pending.draft);
    setErrors({});
    focusError.current = true;
    void submitCreation(pending.request, pending.draft, keys);
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (disabled) return;
    const parsed = parseExpenseDraft({ ...draft, categoryId });
    clearFailure();
    focusError.current = true;
    if ("errors" in parsed) {
      setErrors(parsed.errors);
      return;
    }
    setErrors({});

    if (expense) {
      const refused = await submit(
        (signal) =>
          updateExpense(
            expense.id,
            { version: expense.version, ...parsed.values },
            signal,
          ),
        accept,
      );
      if (refused && refused.code === undefined) setUncertain(expense.status);
      if (refused?.fields.category_id) reload();
      return;
    }
    const input = {
      ...parsed.values,
      status: draft.paid ? ("paid" as const) : ("planned" as const),
      time_zone: timeZone,
    };
    const fingerprint = JSON.stringify(input);
    const key = keys[fingerprint] ?? crypto.randomUUID();
    const nextKeys = { ...keys, [fingerprint]: key };
    setKeys(nextKeys);
    await submitCreation({ ...input, operation_key: key }, draft, nextKeys);
  }

  const retryAction = pending ? (
    <Button
      variant="secondary"
      disabled={disabled || read.status === "loading"}
      onClick={retryCreation}
    >
      Repetir tentativa
    </Button>
  ) : undefined;

  return (
    <Modal
      open
      title={expense ? "Editar despesa" : "Nova despesa"}
      onClose={close}
      closeDisabled={submitting}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      {saved ? (
        <>
          <Feedback
            variant="success"
            title={expense ? "Despesa atualizada" : "Despesa cadastrada"}
          >
            {savedDescription(saved, paidPeriod)}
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
          onSubmit={(event) => void save(event)}
        >
          <TextField
            label="Descrição"
            value={draft.description}
            disabled={disabled}
            error={fieldErrors.description}
            onChange={(event) =>
              change("description", { description: event.currentTarget.value })
            }
          />
          <SelectField
            label="Categoria"
            value={categoryId}
            disabled={disabled}
            error={fieldErrors.category_id}
            hint={
              read.status === "loading" ? "Carregando categorias…" : undefined
            }
            onChange={(event) =>
              change("category_id", { categoryId: event.currentTarget.value })
            }
          >
            {categoryId === "" ? <option value="">Selecione</option> : null}
            {options.map((category) => (
              <option key={category.id} value={category.id}>
                {category.name}
                {category.active ? "" : " (inativa)"}
              </option>
            ))}
          </SelectField>
          {read.status === "error" ? (
            <Feedback
              variant="error"
              title="Não foi possível consultar as categorias"
              action={<Button onClick={reload}>Tentar novamente</Button>}
            >
              O preenchimento foi mantido.
            </Feedback>
          ) : null}
          <TextField
            label="Valor"
            inputMode="decimal"
            placeholder="0,00"
            value={draft.amount}
            disabled={disabled}
            error={fieldErrors.amount_cents}
            onChange={(event) =>
              change("amount_cents", { amount: event.currentTarget.value })
            }
          />
          {expense ? null : (
            <CheckboxField
              label="Já foi paga"
              checked={draft.paid}
              disabled={disabled}
              onChange={(event) =>
                change("planned_date", { paid: event.currentTarget.checked })
              }
            />
          )}
          {draft.paid ? (
            <TextField
              label="Data do pagamento"
              type="date"
              value={draft.paidDate}
              disabled={disabled}
              error={fieldErrors.paid_date}
              onChange={(event) =>
                change("paid_date", { paidDate: event.currentTarget.value })
              }
            />
          ) : null}
          <TextField
            label="Data prevista"
            type="date"
            value={plannedDateOf(draft)}
            disabled={disabled}
            error={fieldErrors.planned_date}
            onChange={(event) =>
              change("planned_date", { plannedDate: event.currentTarget.value })
            }
          />
          {readOnly ? (
            <Feedback variant="warning" title="Modo somente leitura">
              O acesso do estabelecimento está expirado.
            </Feedback>
          ) : null}
          {pending && !failure ? (
            <Feedback
              variant="warning"
              title="A última tentativa pode ter sido registrada"
              action={retryAction}
            >
              A opção “Repetir tentativa” restaura e envia os dados originais.
            </Feedback>
          ) : null}
          {failure?.code === "time_zone_changed" ? (
            <Feedback variant="warning" title="O fuso do estabelecimento mudou">
              Confira as datas antes de cadastrar.
            </Feedback>
          ) : stale ? (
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
              Atualize a lista para conferir os dados atuais antes de editar.
            </Feedback>
          ) : failure && !refusedField ? (
            <Feedback
              variant="error"
              title="Não foi possível salvar a despesa"
              action={failure.code === undefined ? retryAction : undefined}
            >
              {expense
                ? "Confira os dados e tente novamente."
                : "Tente novamente. Repetir com os mesmos dados não duplica a despesa."}
            </Feedback>
          ) : null}
          <ModalActions>
            <Button variant="secondary" disabled={submitting} onClick={close}>
              Cancelar
            </Button>
            <Button
              type="submit"
              disabled={disabled || stale || read.status === "loading"}
            >
              {submitting ? "Salvando…" : expense ? "Salvar" : "Cadastrar"}
            </Button>
          </ModalActions>
        </form>
      )}
    </Modal>
  );
}

function savedDescription(expense: Expense, period?: FinancialPeriod) {
  return expense.paid_date
    ? paidDescription(expense.paid_date, period)
    : `Prevista para ${civilDateLabel(expense.planned_date)}.`;
}
