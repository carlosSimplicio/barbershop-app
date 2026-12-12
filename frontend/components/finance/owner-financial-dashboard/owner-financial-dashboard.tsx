"use client";

import { useRouter } from "next/navigation";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import { OwnerPanelPage } from "@/components/session/owner-panel-shell/owner-panel-page";
import { Button, Feedback, MetricGroup, type Metric } from "@/components/ui";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  isFinancialDashboard,
  readFinancialDashboard,
  type DashboardFilters,
  type DashboardQuery,
  type FinancialDashboard,
} from "@/lib/finance/financial-dashboard";

import { ConsultedPeriod } from "../period-filter/consulted-period";
import { PeriodFilter, usePeriodDraft } from "../period-filter/period-filter";
import {
  ConsultedDashboardFilters,
  DashboardFilterFields,
} from "./dashboard-filters";
import { DashboardExpenseTable } from "./dashboard-expense-table";
import { DashboardServiceTable } from "./dashboard-service-table";
import styles from "./owner-financial-dashboard.module.css";

type ReadState =
  | { status: "loading"; dashboard?: FinancialDashboard }
  | { status: "error" | "unauthorized" }
  | { status: "success"; dashboard: FinancialDashboard };

type DashboardRequest = {
  query: DashboardQuery;
  recoverEmptyPages: boolean;
};

const counters = new Intl.NumberFormat("pt-BR");
const firstPages = {
  serviceOffset: FIRST_PAGE_OFFSET,
  expenseOffset: FIRST_PAGE_OFFSET,
};

export function OwnerFinancialDashboard() {
  const { state } = useAuthSession();
  if (state.status !== "authenticated") return null;
  const { establishment_id, user_id } = state.principal;
  return <DashboardContent key={JSON.stringify([establishment_id, user_id])} />;
}

function DashboardContent() {
  const router = useRouter();
  const { reload } = useAuthSession();
  const periodDraft = usePeriodDraft();
  const [filterDraft, setFilterDraft] = useState<DashboardFilters>({});
  const [request, setRequest] = useState<DashboardRequest>({
    query: firstPages,
    recoverEmptyPages: true,
  });
  const { query, recoverEmptyPages } = request;
  const [read, setRead] = useState<ReadState>({ status: "loading" });
  const pending = useRef<AbortController | null>(null);
  const serviceNavigation = useRef<HTMLElement>(null);
  const expenseNavigation = useRef<HTMLElement>(null);
  const refreshButton = useRef<HTMLButtonElement>(null);
  const retryButton = useRef<HTMLButtonElement>(null);
  const focusRetry = useRef(false);

  const showResult = useEffectEvent((dashboard: FinancialDashboard) => {
    periodDraft.showEffective({
      start: dashboard.start_date,
      end: dashboard.end_date,
    });
    setRead({ status: "success", dashboard });
  });
  const leaveForPasswordChange = useEffectEvent(() => {
    setRead({ status: "unauthorized" });
    void reload();
    router.replace("/testes");
  });
  const showError = useEffectEvent(() => {
    const focused = document.activeElement;
    focusRetry.current =
      focused === serviceNavigation.current ||
      focused === expenseNavigation.current;
    setRead({ status: "error" });
  });

  useEffect(() => {
    if (read.status === "error" && focusRetry.current) {
      retryButton.current?.focus();
    }
  }, [read.status]);

  useEffect(() => {
    const controller = new AbortController();
    pending.current = controller;
    void readFinancialDashboard(query, controller.signal)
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
        if (
          result.state === "success" &&
          result.status === 200 &&
          isFinancialDashboard(result.data, query)
        ) {
          const serviceOffset = offsetAfterEmptyPage(
            result.data.service_records,
          );
          const expenseOffset = result.data.expenses
            ? offsetAfterEmptyPage(result.data.expenses)
            : query.expenseOffset;
          if (
            recoverEmptyPages &&
            (serviceOffset !== query.serviceOffset ||
              expenseOffset !== query.expenseOffset)
          ) {
            setRequest({
              query: { ...query, serviceOffset, expenseOffset },
              recoverEmptyPages: false,
            });
            return;
          }
          showResult(result.data);
          return;
        }
        showError();
      })
      .catch(() => {
        if (!controller.signal.aborted) showError();
      });
    return () => controller.abort();
  }, [query, recoverEmptyPages]);

  function load(next: DashboardQuery, dashboard?: FinancialDashboard) {
    pending.current?.abort();
    setRead({ status: "loading", dashboard });
    setRequest({ query: next, recoverEmptyPages: true });
  }

  if (read.status === "unauthorized") return null;

  // Reading the same selection again keeps its last confirmed result, marked busy.
  const dashboard = "dashboard" in read ? read.dashboard : undefined;

  function queryWithEffectivePeriod() {
    const period =
      read.status === "success"
        ? { start: read.dashboard.start_date, end: read.dashboard.end_date }
        : query.period;
    return { ...query, period };
  }

  function refresh() {
    load(queryWithEffectivePeriod(), dashboard);
  }

  function retry() {
    // The retry button leaves the page while loading, so focus moves to an action that stays.
    refreshButton.current?.focus({ preventScroll: true });
    refresh();
  }

  function changePage(
    offset: Partial<Pick<DashboardQuery, "serviceOffset" | "expenseOffset">>,
    navigation: HTMLElement | null,
  ) {
    if (read.status !== "success") return;
    navigation?.focus({ preventScroll: true });
    load({ ...queryWithEffectivePeriod(), ...offset }, read.dashboard);
  }

  const loading = read.status === "loading";

  return (
    <OwnerPanelPage
      title="Financeiro"
      description="Confira os indicadores do período e os lançamentos que os compõem."
      actions={
        <Button ref={refreshButton} variant="secondary" onClick={refresh}>
          Atualizar
        </Button>
      }
    >
      <PeriodFilter
        draft={periodDraft}
        label="Filtros financeiros"
        onConsult={(period) =>
          load({ ...firstPages, period, filters: filterDraft })
        }
      >
        <DashboardFilterFields
          filters={filterDraft}
          onChange={setFilterDraft}
        />
      </PeriodFilter>
      {loading ? <p role="status">Carregando financeiro…</p> : null}
      {read.status === "error" ? (
        <Feedback
          variant="error"
          title="Não foi possível consultar o financeiro"
          action={
            <Button ref={retryButton} onClick={retry}>
              Tentar novamente
            </Button>
          }
        >
          Tente consultar novamente.
        </Feedback>
      ) : null}
      {dashboard ? (
        <div aria-busy={loading} className={styles.results}>
          <ConsultedPeriod
            start={dashboard.start_date}
            end={dashboard.end_date}
          />
          {query.filters && !dashboard.expenses ? (
            <ConsultedDashboardFilters filters={query.filters} />
          ) : null}
          <MetricGroup
            busy={loading}
            label="Indicadores do período"
            metrics={dashboardMetrics(dashboard)}
          />
          <DashboardServiceTable
            page={dashboard.service_records}
            timeZone={dashboard.time_zone}
            busy={loading}
            navigationRef={serviceNavigation}
            onPageChange={(serviceOffset) =>
              changePage({ serviceOffset }, serviceNavigation.current)
            }
          />
          {dashboard.expenses ? (
            <DashboardExpenseTable
              page={dashboard.expenses}
              busy={loading}
              navigationRef={expenseNavigation}
              onPageChange={(expenseOffset) =>
                changePage({ expenseOffset }, expenseNavigation.current)
              }
            />
          ) : null}
        </div>
      ) : null}
    </OwnerPanelPage>
  );
}

function offsetAfterEmptyPage(page: {
  items: readonly unknown[];
  offset: number;
}) {
  return page.items.length > 0 ? page.offset : FIRST_PAGE_OFFSET;
}

function dashboardMetrics({ summary, expenses }: FinancialDashboard): Metric[] {
  const metrics: Metric[] = [
    {
      key: "revenue",
      label: "Faturamento bruto",
      value: formatOfferingPrice(summary.revenue_cents),
    },
    {
      key: "commissions",
      label: "Comissões",
      value: formatOfferingPrice(summary.commission_cents),
    },
  ];
  if (expenses) {
    metrics.push(
      {
        key: "expenses",
        label: "Despesas pagas",
        value: formatOfferingPrice(expenses.total_cents),
      },
      {
        key: "net",
        label: "Resultado líquido",
        value: formatOfferingPrice(expenses.net_income_cents),
      },
    );
  }
  return metrics.concat([
    {
      key: "count",
      label: "Atendimentos concluídos",
      value: counters.format(summary.completed_count),
    },
    {
      key: "ticket",
      label: "Ticket médio",
      value: formatOfferingPrice(summary.average_ticket_cents),
    },
  ]);
}
