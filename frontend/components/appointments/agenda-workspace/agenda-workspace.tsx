"use client";

import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import { OwnerPanelPage } from "@/components/session/owner-panel-shell/owner-panel-page";
import { OwnerPanelShell } from "@/components/session/owner-panel-shell/owner-panel-shell";
import {
  ActionLink,
  Button,
  Feedback,
  RecordListPanel,
  RecordSummary,
  TextField,
} from "@/components/ui";
import {
  listAgenda,
  type AgendaAppointment,
  type AgendaBooking,
  type AgendaPage,
  type AgendaQuery,
} from "@/lib/appointments/agenda-api";
import {
  agendaStates,
  agendaTimeFormatters,
  isAgendaPage,
} from "@/lib/appointments/agenda-display";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import { bookingLocalDate } from "@/lib/establishment/public-booking";
import type { Professional } from "@/lib/professionals/professionals-api";

import { AgendaCreateModal } from "./agenda-create-modal";
import { AgendaProfessionalFilter } from "./agenda-professional-filter";
import styles from "./agenda-workspace.module.css";

type AgendaRead =
  | { status: "error" | "unauthorized" }
  | { status: "success"; page: AgendaPage };

type AgendaWorkspaceProps = {
  owner: boolean;
  professionalId?: string;
};

export function AgendaEntry() {
  const { state } = useAuthSession();
  if (state.status !== "authenticated") return null;
  const principal = state.principal;
  const owner = principal.role === "owner";
  const content = (
    <AgendaWorkspace
      key={`${principal.establishment_id}:${principal.user_id}:${principal.role}`}
      owner={owner}
      professionalId={owner ? undefined : principal.user_id}
    />
  );

  return owner ? (
    <OwnerPanelShell activePage="agenda">{content}</OwnerPanelShell>
  ) : (
    <main className="page-shell">{content}</main>
  );
}

export function AgendaWorkspace({
  owner,
  professionalId,
}: AgendaWorkspaceProps) {
  const router = useRouter();
  const { reload } = useAuthSession();
  const [query, setQuery] = useState<AgendaQuery>({
    offset: FIRST_PAGE_OFFSET,
  });
  const [selection, setSelection] = useState<Professional>();
  const [defaultDate, setDefaultDate] = useState("");
  const [creationDate, setCreationDate] = useState<string>();
  const [readOnly, setReadOnly] = useState(false);
  const createButton = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLElement>(null);
  const [read, setRead] = useState<{
    query: AgendaQuery;
    result: AgendaRead;
  }>();
  const current = read?.query === query ? read.result : undefined;
  const page = current?.status === "success" ? current.page : undefined;

  useEffect(() => {
    const controller = new AbortController();
    void listAgenda(query, controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        if (response.status === 401) {
          setRead({ query, result: { status: "unauthorized" } });
          return;
        }
        if (
          response.state === "error" &&
          response.error.code === "password_change_required"
        ) {
          setRead({ query, result: { status: "unauthorized" } });
          void reload();
          router.replace("/testes");
          return;
        }
        if (
          response.state !== "success" ||
          response.status !== 200 ||
          !isAgendaPage(response.data, query) ||
          (professionalId &&
            response.data.appointments.some(
              (item) => item.professional_id !== professionalId,
            ))
        ) {
          setRead({ query, result: { status: "error" } });
          return;
        }
        if (!query.date) setDefaultDate(response.data.date);
        setRead({ query, result: { status: "success", page: response.data } });
      })
      .catch(() => {
        if (!controller.signal.aborted)
          setRead({ query, result: { status: "error" } });
      });
    return () => controller.abort();
  }, [query, professionalId, reload, router]);

  if (current?.status === "unauthorized") return null;

  const canWrite = !!page?.can_write && !readOnly;
  const formatters = page ? agendaTimeFormatters(page.time_zone) : undefined;

  function acceptBooking(booking: AgendaBooking) {
    if (
      !page ||
      page.date !==
        bookingLocalDate(
          new Date(booking.appointment.starts_at),
          booking.time_zone,
        ) ||
      (query.professionalId &&
        booking.appointment.professional_id !== query.professionalId)
    )
      return;

    if (page.offset !== FIRST_PAGE_OFFSET) {
      setQuery((previous) => ({ ...previous, date: page.date }));
      return;
    }
    const retained = page.appointments.filter(
      (item) => item.id !== booking.appointment.id,
    );
    const ordered = [...retained, booking.appointment].sort(
      (left, right) =>
        Date.parse(left.starts_at) - Date.parse(right.starts_at) ||
        left.id.localeCompare(right.id),
    );
    setRead({
      query,
      result: {
        status: "success",
        page: {
          ...page,
          appointments: ordered.slice(0, page.limit),
          has_more: page.has_more || ordered.length > page.limit,
        },
      },
    });
  }

  function appointmentRow(item: AgendaAppointment) {
    if (!formatters) return null;
    const start = new Date(item.starts_at);
    const end = new Date(item.ends_at);
    const crossesDate =
      formatters.civilDate.format(start) !== formatters.civilDate.format(end);
    return (
      <RecordSummary
        title={item.client_name}
        status={{
          label: agendaStates[item.state],
          tone: item.state === "completed" ? "success" : "neutral",
        }}
      >
        <span>{item.service_name}</span>
        {owner ? <span>{item.professional_name}</span> : null}
        <span className={styles.interval}>
          <time dateTime={item.starts_at}>{formatters.time.format(start)}</time>
          <span>até</span>
          <time dateTime={item.ends_at}>
            {crossesDate ? `${formatters.civilDate.format(end)} às ` : ""}
            {formatters.time.format(end)}
          </time>
        </span>
      </RecordSummary>
    );
  }

  return (
    <OwnerPanelPage
      title="Agenda"
      description="Consulte os agendamentos por dia."
      actions={
        <div className={styles.pageActions}>
          {!owner ? (
            <ActionLink href="/testes" variant="secondary">
              Voltar
            </ActionLink>
          ) : null}
          <Button
            ref={createButton}
            disabled={!canWrite || !!creationDate}
            aria-haspopup="dialog"
            onClick={() => {
              if (page && canWrite) setCreationDate(page.date);
            }}
          >
            Novo agendamento
          </Button>
        </div>
      }
    >
      {creationDate ? (
        <AgendaCreateModal
          date={creationDate}
          professionalId={professionalId}
          canWrite={canWrite}
          triggerRef={createButton}
          fallbackFocusRef={list}
          onClose={() => setCreationDate(undefined)}
          onConfirmed={acceptBooking}
          onReadOnly={() => setReadOnly(true)}
          onSessionRefused={(requiresPasswordChange) => {
            setRead({ query, result: { status: "unauthorized" } });
            if (requiresPasswordChange) {
              void reload();
              router.replace("/testes");
            }
          }}
        />
      ) : null}
      <div className={styles.filters}>
        <div className={styles.dateControls}>
          <TextField
            label="Data"
            type="date"
            value={query.date ?? defaultDate}
            onChange={(event) => {
              const date = event.currentTarget.value || undefined;
              setQuery((previous) => ({
                ...previous,
                date,
                offset: FIRST_PAGE_OFFSET,
              }));
            }}
          />
          <Button
            variant="secondary"
            onClick={() =>
              setQuery((previous) => ({
                ...previous,
                date: undefined,
                offset: FIRST_PAGE_OFFSET,
              }))
            }
          >
            Hoje
          </Button>
        </div>
        {owner ? (
          <AgendaProfessionalFilter
            selected={selection}
            onSelect={(professional) => {
              setSelection(professional);
              setQuery((previous) => ({
                ...previous,
                date: previous.date ?? page?.date,
                professionalId: professional?.id,
                offset: FIRST_PAGE_OFFSET,
              }));
            }}
          />
        ) : null}
      </div>
      {readOnly || (page && !page.can_write) ? (
        <Feedback title="Modo somente leitura" variant="warning">
          Você pode consultar os agendamentos. O acesso do estabelecimento está
          expirado.
        </Feedback>
      ) : null}
      <RecordListPanel
        ref={list}
        title="Agendamentos do dia"
        label="Agendamentos do dia"
        paginationLabel="Páginas da agenda"
        view={
          page
            ? { status: "success", page: { ...page, items: page.appointments } }
            : { status: current?.status === "error" ? "error" : "loading" }
        }
        busy={false}
        messages={{
          loading: "Carregando agendamentos…",
          empty: "Nenhum agendamento neste dia.",
          errorTitle: "Não foi possível consultar a agenda",
          errorDescription: "Verifique sua conexão e tente novamente.",
        }}
        getKey={(item) => item.id}
        renderItem={appointmentRow}
        onRefresh={() =>
          setQuery((previous) => ({
            ...previous,
            date: previous.date ?? page?.date,
          }))
        }
        onPageChange={(offset) =>
          setQuery((previous) => ({
            ...previous,
            date: previous.date ?? page?.date,
            offset,
          }))
        }
      />
    </OwnerPanelPage>
  );
}
