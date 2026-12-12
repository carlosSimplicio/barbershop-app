"use client";

import { useRouter } from "next/navigation";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import { Button, Feedback, MetricGroup, type Metric } from "@/components/ui";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  isFinancialDashboard,
  readFinancialDashboard,
  type DashboardQuery,
  type FinancialDashboard,
} from "@/lib/finance/financial-dashboard";

import { ConsultedPeriod } from "../period-filter/consulted-period";
import { PeriodFilter, usePeriodDraft } from "../period-filter/period-filter";
import { DashboardServiceTable } from "./dashboard-service-table";
import styles from "./owner-financial-dashboard.module.css";

type ReadState =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "success"; dashboard: FinancialDashboard };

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
  const [query, setQuery] = useState<DashboardQuery>(firstPages);
  const [read, setRead] = useState<ReadState>({ status: "loading" });
  const pending = useRef<AbortController | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);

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
          const page = result.data.service_records;
          if (page.offset > FIRST_PAGE_OFFSET && page.items.length === 0) {
            setQuery({
              ...query,
              serviceOffset: Math.max(
                FIRST_PAGE_OFFSET,
                page.offset - page.limit,
              ),
            });
            return;
          }
          showResult(result.data);
          return;
        }
        setRead({ status: "error" });
      })
      .catch(() => {
        if (!controller.signal.aborted) setRead({ status: "error" });
      });
    return () => controller.abort();
  }, [query]);

  function load(next: DashboardQuery) {
    pending.current?.abort();
    setRead({ status: "loading" });
    setQuery({ ...next });
  }

  if (read.status === "unauthorized") return null;

  function refresh() {
    const period =
      read.status === "success"
        ? { start: read.dashboard.start_date, end: read.dashboard.end_date }
        : query.period;
    load({ ...query, period });
  }

  return (
    <section
      className={styles.workspace}
      aria-labelledby="financial-dashboard-heading"
    >
      <header className={styles.heading}>
        <h1 id="financial-dashboard-heading" ref={heading} tabIndex={-1}>
          Financeiro
        </h1>
        <Button
          type="button"
          variant="secondary"
          disabled={read.status !== "success"}
          onClick={refresh}
        >
          Atualizar
        </Button>
      </header>
      <PeriodFilter
        draft={periodDraft}
        onConsult={(period) => load({ ...firstPages, period })}
      />
      {read.status === "loading" ? (
        <p role="status">Carregando financeiro…</p>
      ) : null}
      {read.status === "error" ? (
        <Feedback
          variant="error"
          title="Não foi possível consultar o financeiro"
          action={<Button onClick={refresh}>Tentar novamente</Button>}
        >
          Tente consultar novamente.
        </Feedback>
      ) : null}
      {read.status === "success" ? (
        <>
          <ConsultedPeriod
            start={read.dashboard.start_date}
            end={read.dashboard.end_date}
          />
          <MetricGroup
            label="Indicadores do período"
            metrics={dashboardMetrics(read.dashboard)}
          />
          <DashboardServiceTable
            page={read.dashboard.service_records}
            timeZone={read.dashboard.time_zone}
            onPageChange={(serviceOffset) => {
              heading.current?.focus();
              load({
                ...query,
                serviceOffset,
                period: {
                  start: read.dashboard.start_date,
                  end: read.dashboard.end_date,
                },
              });
            }}
          />
          {read.dashboard.summary.completed_count === 0 &&
          read.dashboard.expenses?.total_cents === 0 ? (
            <p role="status">Nenhum lançamento financeiro neste período.</p>
          ) : null}
        </>
      ) : null}
    </section>
  );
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
