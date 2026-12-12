"use client";

import { useRouter } from "next/navigation";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import { OwnerPanelPage } from "@/components/session/owner-panel-shell/owner-panel-page";
import {
  Feedback,
  RecordListPanel,
  SegmentedControl,
  type RecordListView,
} from "@/components/ui";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  isExpensesPage,
  listExpenses,
  type Expense,
  type ExpensesPage,
  type ExpensesQuery,
  type ExpenseStatus,
} from "@/lib/finance/expenses";
import type { FinancialPeriod } from "@/lib/finance/period";

import { ConsultedPeriod } from "../period-filter/consulted-period";
import { PeriodFilter, usePeriodDraft } from "../period-filter/period-filter";
import { ExpenseSummary } from "./expense-summary";
import styles from "./expenses-workspace.module.css";

type ReadState =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "success"; page: ExpensesPage };

const lists: readonly { value: ExpenseStatus; label: string }[] = [
  { value: "planned", label: "Previstas" },
  { value: "paid", label: "Pagas" },
  { value: "canceled", label: "Canceladas" },
];

const listTexts: Record<ExpenseStatus, { title: string; empty: string }> = {
  planned: { title: "Despesas previstas", empty: "Nenhuma despesa prevista." },
  paid: {
    title: "Despesas pagas",
    empty: "Nenhuma despesa paga neste período.",
  },
  canceled: {
    title: "Despesas canceladas",
    empty: "Nenhuma despesa cancelada.",
  },
};

export function ExpensesWorkspace() {
  const { state } = useAuthSession();
  if (state.status !== "authenticated" || state.principal.role !== "owner")
    return null;
  return (
    <ExpensesContent
      key={`${state.principal.user_id}:${state.principal.establishment_id}`}
    />
  );
}

function ExpensesContent() {
  const router = useRouter();
  const { reload } = useAuthSession();
  const [query, setQuery] = useState<ExpensesQuery>({
    status: "planned",
    offset: FIRST_PAGE_OFFSET,
  });
  const [read, setRead] = useState<ReadState>({ status: "loading" });
  // Keeps the last answer, so the notice does not blink while a list loads.
  const [readOnly, setReadOnly] = useState(false);
  const [chosenPeriod, setChosenPeriod] = useState<FinancialPeriod>();
  const periodDraft = usePeriodDraft();
  const listRef = useRef<HTMLElement>(null);

  const showPage = useEffectEvent((page: ExpensesPage) => {
    setRead({ status: "success", page });
    setReadOnly(!page.can_write);
    const period = pagePeriod(page);
    if (period) periodDraft.showEffective(period);
  });

  const leaveForPasswordChange = useEffectEvent(() => {
    setRead({ status: "unauthorized" });
    void reload();
    router.replace("/testes");
  });

  useEffect(() => {
    const controller = new AbortController();
    void listExpenses(query, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        if (result.status === 401) {
          setRead({ status: "unauthorized" });
          return;
        }
        if (
          result.state === "error" &&
          result.error.code === "password_change_required"
        ) {
          leaveForPasswordChange();
          return;
        }
        const page =
          result.state === "success" && result.status === 200
            ? result.data
            : null;
        if (!isExpensesPage(page, query)) {
          setRead({ status: "error" });
          return;
        }
        if (query.offset > FIRST_PAGE_OFFSET && page.expenses.length === 0) {
          // Expenses can leave a list after a change; return to a page that still exists.
          setQuery((current) => ({
            ...current,
            offset: Math.max(FIRST_PAGE_OFFSET, current.offset - page.limit),
          }));
          return;
        }
        showPage(page);
      })
      .catch(() => {
        if (!controller.signal.aborted) setRead({ status: "error" });
      });
    return () => controller.abort();
  }, [query]);

  function loadQuery(next: ExpensesQuery) {
    setRead({ status: "loading" });
    // A new object reads again even when the list and page are unchanged.
    setQuery(next);
  }

  function showList(status: ExpenseStatus) {
    loadQuery({
      status,
      period: status === "paid" ? chosenPeriod : undefined,
      offset: FIRST_PAGE_OFFSET,
    });
  }

  if (read.status === "unauthorized") return null;

  const page = read.status === "success" ? read.page : null;
  const period = page ? pagePeriod(page) : undefined;
  const texts = listTexts[query.status];
  const listView: RecordListView<Expense> =
    read.status === "success"
      ? {
          status: "success",
          page: {
            items: read.page.expenses,
            limit: read.page.limit,
            offset: read.page.offset,
            has_more: read.page.has_more,
          },
        }
      : read;

  return (
    <OwnerPanelPage
      title="Despesas"
      description="Acompanhe o que está previsto, atrasado e pago no estabelecimento."
    >
      <div className={styles.workspace}>
        {readOnly ? (
          <Feedback variant="warning" title="Modo somente leitura">
            Você pode consultar as despesas. Alterações ficam disponíveis com
            acesso ativo.
          </Feedback>
        ) : null}
        <SegmentedControl
          label="Situação das despesas"
          options={lists}
          value={query.status}
          onChange={showList}
        />
        {query.status === "paid" ? (
          <PeriodFilter
            draft={periodDraft}
            onConsult={(next) => {
              setChosenPeriod(next);
              loadQuery({
                status: "paid",
                period: next,
                offset: FIRST_PAGE_OFFSET,
              });
            }}
          />
        ) : null}
        {period ? <ConsultedPeriod {...period} /> : null}
        <RecordListPanel
          ref={listRef}
          title={texts.title}
          label="Lista de despesas"
          paginationLabel="Paginação das despesas"
          view={listView}
          busy={read.status === "loading"}
          messages={{
            loading: "Carregando despesas…",
            empty: texts.empty,
            errorTitle: "Não foi possível consultar as despesas",
            errorDescription: "Verifique sua conexão e tente novamente.",
          }}
          getKey={(expense) => expense.id}
          onRefresh={() => loadQuery({ ...query })}
          onPageChange={(offset) => {
            // Later pages keep the displayed period even if the default one moves past midnight.
            loadQuery({ ...query, period: period ?? query.period, offset });
            listRef.current?.focus();
          }}
          renderItem={(expense) => (
            <ExpenseSummary
              expense={expense}
              timeZone={page?.time_zone ?? ""}
            />
          )}
        />
      </div>
    </OwnerPanelPage>
  );
}

/** Only paid expenses are filtered by period. */
function pagePeriod(page: ExpensesPage): FinancialPeriod | undefined {
  return page.start_date && page.end_date
    ? { start: page.start_date, end: page.end_date }
    : undefined;
}
