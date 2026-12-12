"use client";

import { useRouter } from "next/navigation";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import { AgendaReceiptSummary } from "@/components/appointments/agenda-workspace/agenda-receipt-summary";
import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import {
  MetricGroup,
  RecordListPanel,
  RecordSummary,
  type RecordListView,
} from "@/components/ui";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  agendaInstantLabel,
  agendaStates,
} from "@/lib/appointments/agenda-display";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  isServiceRecordsPage,
  listServiceRecords,
  type ServiceRecord,
  type ServiceRecordsPage,
  type ServiceRecordsQuery,
} from "@/lib/finance/service-records";

import { ConsultedPeriod } from "../period-filter/consulted-period";
import { PeriodFilter, usePeriodDraft } from "../period-filter/period-filter";

type ReadState =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "success"; page: ServiceRecordsPage };

const integers = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 0 });

const voidedLabel = "Anulado";

export function ProfessionalServiceRecords() {
  const { state } = useAuthSession();
  if (state.status !== "authenticated") return null;
  return (
    <ServiceRecordsContent
      key={JSON.stringify([
        state.principal.establishment_id,
        state.principal.user_id,
      ])}
      professionalId={state.principal.user_id}
    />
  );
}

function ServiceRecordsContent({ professionalId }: { professionalId: string }) {
  const router = useRouter();
  const { reload } = useAuthSession();
  const [query, setQuery] = useState<ServiceRecordsQuery>({
    offset: FIRST_PAGE_OFFSET,
  });
  const [read, setRead] = useState<ReadState>({ status: "loading" });
  // The indicators keep the last confirmed values, marked busy, while another period loads.
  const [lastPage, setLastPage] = useState<ServiceRecordsPage | null>(null);
  const periodDraft = usePeriodDraft();
  const listRef = useRef<HTMLElement>(null);
  const showPage = useEffectEvent((page: ServiceRecordsPage) => {
    setRead({ status: "success", page });
    setLastPage(page);
    periodDraft.showEffective({ start: page.start_date, end: page.end_date });
  });

  // After a failure the last values must not return as current while a retry loads.
  const showError = useEffectEvent(() => {
    setRead({ status: "error" });
    setLastPage(null);
  });

  const leaveForPasswordChange = useEffectEvent(() => {
    setRead({ status: "unauthorized" });
    void reload();
    router.replace("/testes");
  });

  useEffect(() => {
    const controller = new AbortController();
    void listServiceRecords(query, controller.signal)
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
        if (!isServiceRecordsPage(page, query, professionalId)) {
          showError();
          return;
        }
        if (
          query.offset > FIRST_PAGE_OFFSET &&
          page.service_records.length === 0
        ) {
          // Records can leave a period after a correction; return to a page that still exists.
          setQuery((current) => ({
            ...current,
            offset: Math.max(FIRST_PAGE_OFFSET, current.offset - page.limit),
          }));
          return;
        }
        showPage(page);
      })
      .catch(() => {
        if (!controller.signal.aborted) showError();
      });
    return () => controller.abort();
  }, [query, professionalId]);

  function loadQuery(next: ServiceRecordsQuery) {
    setRead({ status: "loading" });
    // A new object reads again even when the period and page are unchanged.
    setQuery(next);
  }

  if (read.status === "unauthorized") return null;

  const loading = read.status === "loading";
  const listView: RecordListView<ServiceRecord> =
    read.status === "success"
      ? {
          status: "success",
          page: {
            items: read.page.service_records,
            limit: read.page.limit,
            offset: read.page.offset,
            has_more: read.page.has_more,
          },
        }
      : read;
  const timeZone = read.status === "success" ? read.page.time_zone : "";

  return (
    <>
      <PeriodFilter
        draft={periodDraft}
        onConsult={(period) => loadQuery({ period, offset: FIRST_PAGE_OFFSET })}
      />
      {lastPage ? (
        <>
          <ConsultedPeriod
            start={lastPage.start_date}
            end={lastPage.end_date}
          />
          <MetricGroup
            busy={loading}
            label="Indicadores do período"
            metrics={[
              {
                key: "count",
                label: "Atendimentos concluídos",
                value: integers.format(lastPage.summary.completed_count),
              },
              {
                key: "revenue",
                label: "Faturamento",
                value: formatOfferingPrice(lastPage.summary.revenue_cents),
              },
              {
                key: "commission",
                label: "Comissões",
                value: formatOfferingPrice(lastPage.summary.commission_cents),
              },
              {
                key: "ticket",
                label: "Ticket médio",
                value: formatOfferingPrice(
                  lastPage.summary.average_ticket_cents,
                ),
              },
            ]}
          />
        </>
      ) : null}
      <RecordListPanel
        ref={listRef}
        title="Atendimentos do período"
        label="Atendimentos do período"
        paginationLabel="Paginação dos atendimentos"
        view={listView}
        busy={loading}
        messages={{
          loading: "Carregando atendimentos…",
          empty: "Nenhum atendimento concluído neste período.",
          errorTitle: "Não foi possível consultar os atendimentos",
          errorDescription:
            "O período informado foi mantido. Tente consultar novamente.",
        }}
        getKey={(record) => record.id}
        onRefresh={() => loadQuery({ ...query })}
        onPageChange={(offset) => {
          // Later pages keep the displayed period even if the default one moves past midnight.
          const period =
            read.status === "success"
              ? { start: read.page.start_date, end: read.page.end_date }
              : query.period;
          loadQuery({ period, offset });
          listRef.current?.focus();
        }}
        renderItem={(record) => (
          <ServiceRecordSummary record={record} timeZone={timeZone} />
        )}
      />
    </>
  );
}

function ServiceRecordSummary({
  record,
  timeZone,
}: {
  record: ServiceRecord;
  timeZone: string;
}) {
  return (
    <RecordSummary
      title={record.service_name}
      status={{
        label: record.voided_at ? voidedLabel : agendaStates.completed,
        tone: record.voided_at ? "neutral" : "success",
      }}
    >
      <span>{record.client_name ?? "Cliente não identificado"}</span>
      {record.appointment_id ? (
        <>
          <span>
            Reserva de{" "}
            <time dateTime={record.occurred_at}>
              {agendaInstantLabel(record.occurred_at, timeZone)}
            </time>
          </span>
          <span>
            Concluído em{" "}
            <time dateTime={record.completed_at}>
              {agendaInstantLabel(record.completed_at, timeZone)}
            </time>
          </span>
        </>
      ) : (
        <>
          <span>Sem agendamento</span>
          <span>
            Atendido em{" "}
            <time dateTime={record.completed_at}>
              {agendaInstantLabel(record.completed_at, timeZone)}
            </time>
          </span>
        </>
      )}
      <AgendaReceiptSummary
        completion={record}
        priceCents={undefined}
        priceLabel="Preço"
      />
    </RecordSummary>
  );
}
