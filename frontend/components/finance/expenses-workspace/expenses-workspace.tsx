"use client";

import { useRouter } from "next/navigation";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import { OwnerPanelPage } from "@/components/session/owner-panel-shell/owner-panel-page";
import {
  Button,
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
import { advanceCivilDate, type FinancialPeriod } from "@/lib/finance/period";

import { ConsultedPeriod } from "../period-filter/consulted-period";
import { PeriodFilter, usePeriodDraft } from "../period-filter/period-filter";
import { ExpenseCategoriesModal } from "./expense-categories-modal";
import {
  ExpenseChangeDialog,
  type ExpenseChangeKind,
} from "./expense-change-dialog";
import { ExpenseFormModal, type PendingExpense } from "./expense-form-modal";
import { ExpenseHistoryModal } from "./expense-history-modal";
import { ExpenseSummary } from "./expense-summary";
import styles from "./expenses-workspace.module.css";

type ReadState =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "success"; page: ExpensesPage };

/** Today when the page was read, with the browser time at which it arrived. */
type EstablishmentDay = { today: string; timeZone: string; readAt: number };

const lists: readonly { value: ExpenseStatus; label: string }[] = [
  { value: "planned", label: "Previstas" },
  { value: "paid", label: "Pagas" },
  { value: "canceled", label: "Canceladas" },
];

type ExpenseAction = { kind: ExpenseChangeKind | "edit"; label: string };

const editAction: ExpenseAction = { kind: "edit", label: "Editar" };
const cancelAction: ExpenseAction = {
  kind: "cancellation",
  label: "Cancelar despesa",
};

/** Changes each status allows. The history is always available. */
const expenseActions: Record<ExpenseStatus, readonly ExpenseAction[]> = {
  planned: [
    { kind: "payment", label: "Marcar como paga" },
    editAction,
    cancelAction,
  ],
  paid: [
    { kind: "payment-reversal", label: "Desfazer pagamento" },
    editAction,
    cancelAction,
  ],
  canceled: [],
};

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
  const writeAccessRevision = useRef(0);
  const [chosenPeriod, setChosenPeriod] = useState<FinancialPeriod>();
  const periodDraft = usePeriodDraft();
  const listRef = useRef<HTMLElement>(null);
  const categoriesRef = useRef<HTMLButtonElement>(null);
  const createRef = useRef<HTMLButtonElement>(null);
  const actionRef = useRef<HTMLButtonElement>(null);
  // Today and the zone come from the last page read, and outlive the loading of another one.
  const [establishment, setEstablishment] = useState<EstablishmentDay>();
  const [form, setForm] = useState<{ expense?: Expense; today: string }>();
  const [change, setChange] = useState<{
    kind: ExpenseChangeKind;
    expense: Expense;
    today: string;
  }>();
  const [history, setHistory] = useState<Expense>();
  const [pending, setPending] = useState<readonly PendingExpense[]>([]);
  const [managingCategories, setManagingCategories] = useState(false);

  const showPage = useEffectEvent((page: ExpensesPage, revision: number) => {
    setRead({ status: "success", page });
    // A list requested before a refusal may still contain the old write access.
    if (!page.can_write || revision === writeAccessRevision.current) {
      setReadOnly(!page.can_write);
    }
    setEstablishment({
      today: page.today,
      timeZone: page.time_zone,
      readAt: Date.now(),
    });
    const period = pagePeriod(page);
    if (period) periodDraft.showEffective(period);
  });

  function blockWrites() {
    writeAccessRevision.current += 1;
    setReadOnly(true);
  }

  function refuseSession(requiresPasswordChange: boolean) {
    setRead({ status: "unauthorized" });
    if (!requiresPasswordChange) return;
    void reload();
    router.replace("/testes");
  }
  const refuseListSession = useEffectEvent(refuseSession);

  useEffect(() => {
    const controller = new AbortController();
    const revision = writeAccessRevision.current;
    void listExpenses(query, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        if (result.status === 401) {
          refuseListSession(false);
          return;
        }
        if (
          result.state === "error" &&
          result.error.code === "password_change_required"
        ) {
          refuseListSession(true);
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
        showPage(page, revision);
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

  function refresh() {
    loadQuery({ ...query });
  }

  function openForm(expense?: Expense) {
    if (establishment) setForm({ expense, today: currentDay(establishment) });
  }

  function openChange(kind: ExpenseChangeKind, expense: Expense) {
    if (establishment)
      setChange({ kind, expense, today: currentDay(establishment) });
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
  const canWrite = !readOnly && establishment !== undefined;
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
      actions={
        <div className={styles.pageActions}>
          <Button
            ref={categoriesRef}
            variant="secondary"
            aria-haspopup="dialog"
            onClick={() => setManagingCategories(true)}
          >
            Categorias
          </Button>
          <Button
            ref={createRef}
            aria-haspopup="dialog"
            disabled={!canWrite}
            onClick={() => openForm()}
          >
            Nova despesa
          </Button>
        </div>
      }
    >
      <div className={styles.workspace}>
        {form && establishment ? (
          <ExpenseFormModal
            expense={form.expense}
            pending={form.expense ? [] : pending}
            today={form.today}
            timeZone={establishment.timeZone}
            paidPeriod={period}
            readOnly={readOnly}
            triggerRef={form.expense ? actionRef : createRef}
            fallbackFocusRef={listRef}
            onPending={(next) => {
              if (!form.expense) setPending(next);
            }}
            onSaved={(expense) =>
              form.expense ? refresh() : showList(expense.status)
            }
            onRefreshList={(status) => (status ? showList(status) : refresh())}
            onClose={() => setForm(undefined)}
            onReadOnly={blockWrites}
            onSessionRefused={refuseSession}
          />
        ) : null}
        {change ? (
          <ExpenseChangeDialog
            {...change}
            paidPeriod={
              chosenPeriod ?? (page ? currentMonth(page.today) : undefined)
            }
            readOnly={readOnly}
            triggerRef={actionRef}
            fallbackFocusRef={listRef}
            onRefreshList={refresh}
            onClose={() => setChange(undefined)}
            onReadOnly={blockWrites}
            onSessionRefused={refuseSession}
          />
        ) : null}
        {history ? (
          <ExpenseHistoryModal
            expense={history}
            triggerRef={actionRef}
            fallbackFocusRef={listRef}
            onClose={() => setHistory(undefined)}
            onSessionRefused={refuseSession}
          />
        ) : null}
        {managingCategories ? (
          <ExpenseCategoriesModal
            readOnly={readOnly}
            triggerRef={categoriesRef}
            fallbackFocusRef={listRef}
            onChanged={refresh}
            onClose={() => setManagingCategories(false)}
            onReadOnly={blockWrites}
            onSessionRefused={refuseSession}
          />
        ) : null}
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
          onRefresh={refresh}
          onPageChange={(offset) => {
            // Later pages keep the displayed period even if the default one moves past midnight.
            loadQuery({ ...query, period: period ?? query.period, offset });
            listRef.current?.focus();
          }}
          renderItem={(expense) => (
            <ExpenseSummary
              expense={expense}
              timeZone={page?.time_zone ?? ""}
              actions={
                <>
                  {canWrite
                    ? expenseActions[expense.status].map((action) => (
                        <Button
                          key={action.kind}
                          variant="secondary"
                          aria-label={`${action.label}: ${expense.description}`}
                          aria-haspopup="dialog"
                          onClick={(event) => {
                            actionRef.current = event.currentTarget;
                            if (action.kind === "edit") openForm(expense);
                            else openChange(action.kind, expense);
                          }}
                        >
                          {action.label}
                        </Button>
                      ))
                    : null}
                  <Button
                    variant="secondary"
                    aria-label={`Histórico: ${expense.description}`}
                    aria-haspopup="dialog"
                    onClick={(event) => {
                      actionRef.current = event.currentTarget;
                      setHistory(expense);
                    }}
                  >
                    Histórico
                  </Button>
                </>
              }
            />
          )}
        />
      </div>
    </OwnerPanelPage>
  );
}

function currentDay({ today, timeZone, readAt }: EstablishmentDay) {
  return advanceCivilDate(today, timeZone, readAt);
}

/** Mirrors the default period of the API: from the first day of the month to today. */
function currentMonth(today: string): FinancialPeriod {
  return { start: `${today.slice(0, 8)}01`, end: today };
}

/** Only paid expenses are filtered by period. */
function pagePeriod(page: ExpensesPage): FinancialPeriod | undefined {
  return page.start_date && page.end_date
    ? { start: page.start_date, end: page.end_date }
    : undefined;
}
