"use client";

import { useEffect, useEffectEvent, useState } from "react";
import type { RefObject } from "react";

import {
  Button,
  Modal,
  ModalActions,
  RecordListPanel,
  RecordSummary,
} from "@/components/ui";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import { agendaInstantLabel } from "@/lib/appointments/agenda-display";
import {
  describeExpenseChange,
  expenseHistoryTitles,
  isExpenseHistoryPage,
  listExpenseHistory,
  type ExpenseHistoryPage,
} from "@/lib/finance/expense-history";
import type { Expense } from "@/lib/finance/expenses";

import type { ExpenseAccessCallbacks } from "./use-expense-mutation";

type ExpenseHistoryModalProps = Pick<
  ExpenseAccessCallbacks,
  "onSessionRefused"
> & {
  expense: Expense;
  triggerRef: RefObject<HTMLElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onClose: () => void;
};

type HistoryRead = { query: { offset: number }; page?: ExpenseHistoryPage };

export function ExpenseHistoryModal({
  expense,
  triggerRef,
  fallbackFocusRef,
  onClose,
  onSessionRefused,
}: ExpenseHistoryModalProps) {
  const [query, setQuery] = useState({ offset: FIRST_PAGE_OFFSET });
  const [read, setRead] = useState<HistoryRead>();
  const current = read?.query === query ? read : undefined;
  const page = current?.page;
  const { id } = expense;
  const refuseSession = useEffectEvent(onSessionRefused);

  useEffect(() => {
    const controller = new AbortController();
    void listExpenseHistory(id, query.offset, controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        const requiresPassword =
          response.state === "error" &&
          response.error.code === "password_change_required";
        if (response.status === 401 || requiresPassword) {
          refuseSession(requiresPassword);
          return;
        }
        const data = response.state === "success" ? response.data : undefined;
        setRead({
          query,
          page: isExpenseHistoryPage(data, id, query.offset) ? data : undefined,
        });
      })
      .catch(() => {
        if (!controller.signal.aborted) setRead({ query });
      });
    return () => controller.abort();
  }, [id, query]);

  return (
    <Modal
      open
      title="Histórico da despesa"
      description={expense.description}
      onClose={onClose}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      <RecordListPanel
        title="Alterações"
        label="Alterações da despesa"
        paginationLabel="Páginas do histórico"
        view={
          page
            ? { status: "success", page }
            : { status: current ? "error" : "loading" }
        }
        busy={false}
        messages={{
          loading: "Carregando histórico…",
          empty: "Nenhuma alteração registrada.",
          errorTitle: "Não foi possível carregar o histórico",
          errorDescription: "Verifique sua conexão e tente novamente.",
        }}
        getKey={(item) => item.id}
        renderItem={(item) => (
          <RecordSummary title={expenseHistoryTitles[item.kind]}>
            <time dateTime={item.changed_at}>
              {page ? agendaInstantLabel(item.changed_at, page.time_zone) : ""}
            </time>
            <span>Proprietário</span>
            {describeExpenseChange(item).map((line) => (
              <span key={line}>{line}</span>
            ))}
            {item.reason ? <span>Justificativa: {item.reason}</span> : null}
          </RecordSummary>
        )}
        onRefresh={() => setQuery((previous) => ({ ...previous }))}
        onPageChange={(offset) => setQuery({ offset })}
      />
      <ModalActions>
        <Button variant="secondary" onClick={onClose}>
          Fechar
        </Button>
      </ModalActions>
    </Modal>
  );
}
