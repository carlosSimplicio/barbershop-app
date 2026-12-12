"use client";

import { useRouter } from "next/navigation";
import { useEffect, useEffectEvent, useRef, useState } from "react";
import type { FormEvent } from "react";

import { AgendaReceiptSummary } from "@/components/appointments/agenda-workspace/agenda-receipt-summary";
import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import {
  Button,
  MetricGroup,
  RecordListPanel,
  RecordSummary,
  TextField,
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
  validateServicePeriod,
  type ServicePeriod,
  type ServicePeriodErrors,
  type ServiceRecord,
  type ServiceRecordsPage,
  type ServiceRecordsQuery,
} from "@/lib/finance/service-records";

import styles from "./professional-service-records.module.css";

type ReadState =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "success"; page: ServiceRecordsPage };

const integers = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 0 });

// Civil dates carry no instant, so they are formatted in the zone they are parsed in.
const civilDates = new Intl.DateTimeFormat("pt-BR", { timeZone: "UTC" });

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
  const [draft, setDraft] = useState<ServicePeriod>({ start: "", end: "" });
  const [draftEdited, setDraftEdited] = useState(false);
  const [errors, setErrors] = useState<ServicePeriodErrors>({});
  const listRef = useRef<HTMLElement>(null);
  // The fields show the effective period until the professional edits them.
  const showPage = useEffectEvent((page: ServiceRecordsPage) => {
    setRead({ status: "success", page });
    setLastPage(page);
    if (!draftEdited) setDraft({ start: page.start_date, end: page.end_date });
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

  function submitPeriod(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const nextErrors = validateServicePeriod(draft);
    setErrors(nextErrors);
    if (Object.keys(nextErrors).length > 0) return;
    loadQuery({ period: { ...draft }, offset: FIRST_PAGE_OFFSET });
  }

  function editDraft(field: keyof ServicePeriod, value: string) {
    setDraftEdited(true);
    setDraft((current) => ({ ...current, [field]: value }));
    setErrors((current) => ({ ...current, [field]: undefined }));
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
      <form
        aria-label="Período"
        className={styles.period}
        noValidate
        onSubmit={submitPeriod}
      >
        <TextField
          label="Data inicial"
          type="date"
          value={draft.start}
          error={errors.start}
          onChange={(event) => editDraft("start", event.currentTarget.value)}
        />
        <TextField
          label="Data final"
          type="date"
          value={draft.end}
          error={errors.end}
          onChange={(event) => editDraft("end", event.currentTarget.value)}
        />
        <Button className={styles.submit} type="submit">
          Consultar
        </Button>
      </form>
      {lastPage ? (
        <>
          {/* The fields may hold dates that were not submitted yet. */}
          <p className={styles.consulted}>
            Período consultado: {civilDateLabel(lastPage.start_date)} a{" "}
            {civilDateLabel(lastPage.end_date)}
          </p>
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

function civilDateLabel(date: string) {
  return civilDates.format(new Date(`${date}T00:00:00Z`));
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
