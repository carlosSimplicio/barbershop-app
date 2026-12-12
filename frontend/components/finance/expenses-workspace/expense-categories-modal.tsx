"use client";

import { useEffect, useRef, useState } from "react";
import type { FormEvent, RefObject } from "react";

import {
  Button,
  Feedback,
  Modal,
  ModalActions,
  RecordList,
  RecordSummary,
  TextField,
} from "@/components/ui";
import {
  categoryNameMessage,
  createExpenseCategory,
  isExpenseCategory,
  updateExpenseCategory,
  type ExpenseCategory,
} from "@/lib/finance/expenses";

import styles from "./expenses-workspace.module.css";
import { useExpenseCategories } from "./use-expense-categories";
import {
  useExpenseMutation,
  type ExpenseAccessCallbacks,
} from "./use-expense-mutation";

type ExpenseCategoriesModalProps = ExpenseAccessCallbacks & {
  readOnly: boolean;
  triggerRef: RefObject<HTMLElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onChanged: () => void;
  onClose: () => void;
};

export function ExpenseCategoriesModal({
  readOnly,
  triggerRef,
  fallbackFocusRef,
  onChanged,
  onClose,
  onReadOnly,
  onSessionRefused,
}: ExpenseCategoriesModalProps) {
  const categories = useExpenseCategories(onSessionRefused);
  const mutation = useExpenseMutation({ onReadOnly, onSessionRefused });
  // Names the form or record that the last failure belongs to.
  const [target, setTarget] = useState<string>();
  const [name, setName] = useState("");
  const [created, setCreated] = useState<string>();
  const [nameError, setNameError] = useState<string>();
  const nameRef = useRef<HTMLInputElement>(null);
  const returnToName = useRef(false);
  const { read } = categories;
  const loaded = read.status === "success" ? read : undefined;
  const blocked = readOnly || (loaded !== undefined && !loaded.canWrite);
  const disabled = blocked || mutation.submitting;
  const creating = target === undefined;

  useEffect(() => {
    // The field loses the focus while it is disabled by the request.
    if (mutation.submitting || !returnToName.current) return;
    returnToName.current = false;
    nameRef.current?.focus();
  }, [mutation.submitting]);

  function confirm(category: unknown) {
    if (!isExpenseCategory(category)) return false;
    categories.accept(category);
    onChanged();
    return true;
  }

  function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (disabled) return;
    const value = name.trim();
    const error = categoryNameMessage(value);
    setTarget(undefined);
    setCreated(undefined);
    setNameError(error);
    mutation.clearFailure();
    if (error) {
      nameRef.current?.focus();
      return;
    }
    returnToName.current = true;
    void mutation.submit(
      (signal) => createExpenseCategory(value, signal),
      (category) => {
        if (!confirm(category)) return false;
        setName("");
        setCreated(category.name);
        return true;
      },
    );
  }

  function change(
    category: ExpenseCategory,
    fields: { name: string } | { active: boolean },
    onConfirmed?: () => void,
  ) {
    if (disabled) return;
    setTarget(category.id);
    setCreated(undefined);
    void mutation.submit(
      (signal) => updateExpenseCategory(category.id, fields, signal),
      (updated) => {
        if (updated.id !== category.id || !confirm(updated)) return false;
        onConfirmed?.();
        return true;
      },
    );
  }

  const createFailure = creating ? mutation.failure : undefined;

  return (
    <Modal
      open
      title="Categorias de despesas"
      description="As categorias padrão não mudam. Uma categoria desativada continua nas despesas em que já foi usada."
      onClose={onClose}
      closeDisabled={mutation.submitting}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      <div className={styles.workspace}>
        {blocked ? (
          <Feedback variant="warning" title="Modo somente leitura">
            O acesso do estabelecimento está expirado.
          </Feedback>
        ) : null}
        {read.status === "loading" ? (
          <p role="status">Carregando categorias…</p>
        ) : null}
        {read.status === "error" ? (
          <Feedback
            variant="error"
            title="Não foi possível consultar as categorias"
            action={
              <Button onClick={categories.reload}>Tentar novamente</Button>
            }
          >
            Verifique sua conexão e tente novamente.
          </Feedback>
        ) : null}
        {loaded ? (
          <>
            <form noValidate onSubmit={create} className={styles.inlineForm}>
              <TextField
                ref={nameRef}
                label="Nova categoria"
                value={name}
                disabled={disabled}
                error={nameError ?? createFailure?.fields.name}
                onChange={(event) => {
                  setName(event.currentTarget.value);
                  setNameError(undefined);
                  mutation.clearFailure();
                }}
              />
              {createFailure && !createFailure.fields.name ? (
                <Feedback
                  variant="error"
                  title="Não foi possível criar a categoria"
                >
                  Tente novamente ou feche e abra as categorias para conferir a
                  lista.
                </Feedback>
              ) : null}
              {created ? (
                <Feedback variant="success" title="Categoria criada">
                  “{created}” já pode ser usada nas despesas.
                </Feedback>
              ) : null}
              <ModalActions>
                <Button type="submit" disabled={disabled}>
                  Adicionar
                </Button>
              </ModalActions>
            </form>
            <section className={styles.group}>
              <h3>Personalizadas</h3>
              <RecordList
                label="Categorias personalizadas"
                emptyMessage="Nenhuma categoria personalizada."
                items={loaded.categories.filter(isCustom)}
                getKey={(category) => category.id}
                renderItem={(category) => (
                  <CustomCategory
                    category={category}
                    disabled={disabled}
                    submitting={mutation.submitting}
                    failure={
                      target === category.id ? mutation.failure : undefined
                    }
                    onEdit={mutation.clearFailure}
                    onRename={(value, onConfirmed) =>
                      change(category, { name: value }, onConfirmed)
                    }
                    onToggle={() =>
                      change(category, { active: !category.active })
                    }
                  />
                )}
              />
            </section>
            <section className={styles.group}>
              <h3>Padrão</h3>
              <RecordList
                label="Categorias padrão"
                emptyMessage="Nenhuma categoria padrão."
                items={loaded.categories.filter((item) => !isCustom(item))}
                getKey={(category) => category.id}
                renderItem={(category) => (
                  <RecordSummary title={category.name} />
                )}
              />
            </section>
          </>
        ) : null}
        <ModalActions>
          <Button
            variant="secondary"
            disabled={mutation.submitting}
            onClick={onClose}
          >
            Fechar
          </Button>
        </ModalActions>
      </div>
    </Modal>
  );
}

function CustomCategory({
  category,
  disabled,
  submitting,
  failure,
  onEdit,
  onRename,
  onToggle,
}: {
  category: ExpenseCategory;
  disabled: boolean;
  submitting: boolean;
  failure: ReturnType<typeof useExpenseMutation>["failure"];
  onEdit: () => void;
  onRename: (name: string, onConfirmed: () => void) => void;
  onToggle: () => void;
}) {
  const [draft, setDraft] = useState<string>();
  const [error, setError] = useState<string>();
  const renameRef = useRef<HTMLButtonElement>(null);
  const toggleRef = useRef<HTMLButtonElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const nextFocus = useRef<RefObject<HTMLElement | null>>(null);
  const editing = draft !== undefined;

  useEffect(() => {
    // The pending action disables its own control, which loses the focus.
    if (submitting || !nextFocus.current) return;
    nextFocus.current.current?.focus();
    nextFocus.current = null;
  }, [submitting, editing]);

  function finishEditing() {
    nextFocus.current = renameRef;
    setDraft(undefined);
    setError(undefined);
    onEdit();
  }

  const failureMessage =
    failure && !failure.fields.name ? (
      <Feedback variant="error" title="Não foi possível alterar a categoria">
        Tente novamente ou feche e abra as categorias para conferir a lista.
      </Feedback>
    ) : null;

  if (editing)
    return (
      <form
        noValidate
        className={styles.inlineForm}
        onSubmit={(event) => {
          event.preventDefault();
          if (disabled) return;
          const value = draft.trim();
          const message = categoryNameMessage(value);
          setError(message);
          if (message) {
            inputRef.current?.focus();
            return;
          }
          // Only a request gives the focus back; otherwise another row's action would move it here.
          nextFocus.current = inputRef;
          onRename(value, finishEditing);
        }}
      >
        <TextField
          ref={inputRef}
          label={`Novo nome de ${category.name}`}
          value={draft}
          disabled={disabled}
          error={error ?? failure?.fields.name}
          onChange={(event) => {
            setDraft(event.currentTarget.value);
            setError(undefined);
            onEdit();
          }}
        />
        {failureMessage}
        <ModalActions>
          <Button
            variant="secondary"
            disabled={submitting}
            onClick={finishEditing}
          >
            Cancelar
          </Button>
          <Button type="submit" disabled={disabled}>
            Salvar
          </Button>
        </ModalActions>
      </form>
    );

  const action = category.active ? "Desativar" : "Reativar";
  return (
    <>
      <RecordSummary
        title={category.name}
        status={{
          label: category.active ? "Ativa" : "Inativa",
          tone: category.active ? "success" : "neutral",
        }}
        actions={
          <ModalActions>
            <Button
              ref={renameRef}
              variant="secondary"
              aria-label={`Renomear ${category.name}`}
              disabled={disabled}
              onClick={() => {
                nextFocus.current = inputRef;
                setDraft(category.name);
                onEdit();
              }}
            >
              Renomear
            </Button>
            <Button
              ref={toggleRef}
              variant="secondary"
              aria-label={`${action} ${category.name}`}
              disabled={disabled}
              onClick={() => {
                nextFocus.current = toggleRef;
                onToggle();
              }}
            >
              {action}
            </Button>
          </ModalActions>
        }
      />
      {failureMessage}
    </>
  );
}

function isCustom(category: ExpenseCategory) {
  return category.kind === "custom";
}
