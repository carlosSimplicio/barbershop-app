"use client";

import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import { OwnerPanelPage } from "@/components/session/owner-panel-shell/owner-panel-page";
import { OwnerPanelShell } from "@/components/session/owner-panel-shell/owner-panel-shell";
import {
  ActionLink,
  Button,
  Feedback,
  RecordListPanel,
  TextField,
} from "@/components/ui";
import {
  listAgenda,
  type AgendaAlert,
  type AgendaPage,
  type AgendaQuery,
} from "@/lib/appointments/agenda-api";
import {
  agendaTimeFormatters,
  isAgendaPage,
  maximumTimerDelay,
} from "@/lib/appointments/agenda-display";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  agendaRecordInstant,
  agendaRecords,
  placeAgendaRecord,
  type AgendaRecord,
} from "@/lib/appointments/agenda-records";
import {
  bookingLocalDate,
  isBookingDate,
} from "@/lib/establishment/public-booking";

import { AgendaAlerts } from "./agenda-alerts";
import { AgendaAppointmentRow } from "./agenda-appointment-row";
import { AgendaBookingModal } from "./agenda-booking-modal";
import type { AgendaEditor } from "./agenda-editor";
import { AgendaHistoryModal } from "./agenda-history-modal";
import {
  AgendaProfessionalFilter,
  type AgendaProfessional,
} from "./agenda-professional-filter";
import { AgendaStateModal } from "./agenda-state-modal";
import { AgendaWalkInChangeModal } from "./agenda-walk-in-change-modal";
import {
  AgendaWalkInModal,
  type AgendaClockSample,
  type AgendaWalkInDraft,
} from "./agenda-walk-in-modal";
import { AgendaWalkInRow } from "./agenda-walk-in-row";
import styles from "./agenda-workspace.module.css";

// Native date inputs emit years such as 0002 while the year is being typed.
const minimumTypedDate = "1000-01-01";

type AgendaRead =
  | { status: "error" | "unauthorized" }
  | {
      status: "success";
      page: AgendaPage;
      clockSample?: AgendaClockSample;
    };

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
  const [selection, setSelection] = useState<AgendaProfessional>();
  const [defaultDate, setDefaultDate] = useState("");
  const [dateDraft, setDateDraft] = useState<string>();
  const [editor, setEditor] = useState<AgendaEditor>();
  const [readOnly, setReadOnly] = useState(false);
  const [alertsRevision, setAlertsRevision] = useState(0);
  // Outlives the modal, so reopening it can repeat an attempt with an unknown outcome.
  const [walkInDraft, setWalkInDraft] = useState<AgendaWalkInDraft>();
  const [observedAt, setObservedAt] = useState(0);
  const bookingTrigger = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLElement>(null);
  const locatedAppointmentAction = useRef<HTMLButtonElement>(null);
  const [read, setRead] = useState<{
    query: AgendaQuery;
    result: AgendaRead;
  }>();
  const current = read?.query === query ? read.result : undefined;
  const page = current?.status === "success" ? current.page : undefined;
  const clockSample =
    current?.status === "success" ? current.clockSample : undefined;
  const clock = clockSample
    ? clockSample.serverTime + Math.max(0, observedAt - clockSample.receivedAt)
    : undefined;
  const canWrite = !!page?.can_write && !readOnly;
  const onSessionRefused = useCallback(
    (requiresPasswordChange: boolean) => {
      setRead({ query, result: { status: "unauthorized" } });
      if (requiresPasswordChange) {
        void reload();
        router.replace("/testes");
      }
    },
    [query, reload, router],
  );
  const nextScheduledStart =
    canWrite && clock !== undefined
      ? page?.appointments.reduce((next, appointment) => {
          const start = Date.parse(appointment.starts_at);
          return appointment.state === "scheduled" && start > clock
            ? Math.min(next, start)
            : next;
        }, Infinity)
      : undefined;

  useEffect(() => {
    if (
      !clockSample ||
      nextScheduledStart === undefined ||
      !Number.isFinite(nextScheduledStart)
    )
      return;
    const elapsed = performance.now() - clockSample.receivedAt;
    const remaining = nextScheduledStart - clockSample.serverTime - elapsed;
    const delay = Math.min(
      maximumTimerDelay,
      Math.max(0, Math.ceil(remaining)),
    );
    const timeout = setTimeout(() => setObservedAt(performance.now()), delay);
    return () => clearTimeout(timeout);
  }, [clock, clockSample, nextScheduledStart]);

  useEffect(() => {
    if (!canWrite || !clockSample) return;
    function updateClock() {
      setObservedAt(performance.now());
    }
    function updateVisibleClock() {
      if (document.visibilityState === "visible") updateClock();
    }
    window.addEventListener("focus", updateClock);
    document.addEventListener("visibilitychange", updateVisibleClock);
    return () => {
      window.removeEventListener("focus", updateClock);
      document.removeEventListener("visibilitychange", updateVisibleClock);
    };
  }, [canWrite, clockSample]);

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
            agendaRecords(response.data).some(
              ({ item }) => item.professional_id !== professionalId,
            ))
        ) {
          setRead({ query, result: { status: "error" } });
          return;
        }
        if (
          query.offset !== undefined &&
          query.offset > FIRST_PAGE_OFFSET &&
          agendaRecords(response.data).length === 0
        ) {
          const offset = Math.max(
            FIRST_PAGE_OFFSET,
            query.offset - response.data.limit,
          );
          setQuery((previous) =>
            previous === query
              ? {
                  professionalId: query.professionalId,
                  date: response.data.date,
                  offset,
                }
              : previous,
          );
          return;
        }
        if (!query.date) setDefaultDate(response.data.date);
        if (response.data.can_write) setReadOnly(false);
        const { as_of: asOf } = response.data;
        setRead({
          query,
          result: {
            status: "success",
            page: response.data,
            // Advance the server sample using elapsed time, independently of the device clock.
            clockSample: asOf
              ? { serverTime: Date.parse(asOf), receivedAt: performance.now() }
              : undefined,
          },
        });
      })
      .catch(() => {
        if (!controller.signal.aborted)
          setRead({ query, result: { status: "error" } });
      });
    return () => controller.abort();
  }, [query, professionalId, reload, router]);

  useEffect(() => {
    if (
      page &&
      query.appointmentId &&
      document.activeElement === list.current
    ) {
      locatedAppointmentAction.current?.focus();
    }
  }, [page, query.appointmentId]);

  if (current?.status === "unauthorized") return null;

  const formatters = page ? agendaTimeFormatters(page.time_zone) : undefined;

  function refreshAlerts() {
    if (owner) setAlertsRevision((previous) => previous + 1);
  }

  function closeEditor() {
    setEditor(undefined);
  }

  function locateAlert(alert: AgendaAlert, timeZone: string) {
    const { appointment } = alert;
    bookingTrigger.current = null;
    closeEditor();
    setSelection({
      id: appointment.professional_id,
      name: appointment.professional_name,
      active: !alert.professional_inactive,
    });
    setQuery({
      date: bookingLocalDate(new Date(appointment.starts_at), timeZone),
      professionalId: appointment.professional_id,
      appointmentId: appointment.id,
    });
  }

  function acceptRecord(record: AgendaRecord, timeZone: string) {
    if (current?.status !== "success") return;
    const { page } = current;
    const belongsToPage =
      page.date ===
        bookingLocalDate(new Date(agendaRecordInstant(record)), timeZone) &&
      (!query.professionalId ||
        record.item.professional_id === query.professionalId);
    const alreadyListed = agendaRecords(page).some(
      ({ item }) => item.id === record.item.id,
    );
    if (!belongsToPage && !alreadyListed) return;

    if (page.offset !== FIRST_PAGE_OFFSET || (alreadyListed && page.has_more)) {
      selectAgendaPage(page.offset);
      return;
    }
    setRead({
      query,
      result: {
        ...current,
        page: placeAgendaRecord(page, record, belongsToPage),
      },
    });
  }

  function refreshAgenda() {
    refreshAlerts();
    if (page) selectAgendaPage(page.offset);
    else setQuery((previous) => ({ ...previous }));
  }

  function selectAgendaPage(offset: number) {
    setQuery({
      date: query.date ?? page?.date,
      professionalId: query.professionalId,
      offset,
    });
  }

  function acceptChange(record: AgendaRecord) {
    setRead((currentRead) =>
      currentRead?.query === query && currentRead.result.status === "success"
        ? {
            query,
            result: {
              ...currentRead.result,
              page: placeAgendaRecord(currentRead.result.page, record),
            },
          }
        : currentRead,
    );
  }

  const dialogProps = {
    canWrite,
    triggerRef: bookingTrigger,
    fallbackFocusRef: list,
    onClose: closeEditor,
    onReadOnly: () => setReadOnly(true),
    onRefreshAgenda: () => {
      setEditor(undefined);
      refreshAgenda();
    },
    onSessionRefused,
  };

  function openEditor(trigger: HTMLButtonElement, next: AgendaEditor) {
    bookingTrigger.current = trigger;
    setEditor(next);
  }

  function recordRow(record: AgendaRecord) {
    if (!formatters || !page) return null;
    const rowProps = {
      owner,
      canWrite,
      disabled: !!editor,
      date: page.date,
      timeZone: page.time_zone,
      formatters,
      onEdit: openEditor,
    };
    if (record.kind === "walk-in")
      return <AgendaWalkInRow {...rowProps} walkIn={record.item} />;
    const { item } = record;
    return (
      <AgendaAppointmentRow
        {...rowProps}
        appointment={item}
        started={clock !== undefined && Date.parse(item.starts_at) <= clock}
        historyRef={
          item.id === query.appointmentId ? locatedAppointmentAction : undefined
        }
      />
    );
  }

  return (
    <OwnerPanelPage
      title="Agenda"
      description="Consulte os agendamentos e atendimentos por dia."
      actions={
        <div className={styles.pageActions}>
          {!owner ? (
            <ActionLink href="/testes" variant="secondary">
              Voltar
            </ActionLink>
          ) : null}
          <Button
            variant="secondary"
            disabled={!canWrite || !!editor || !page?.walk_ins || !clockSample}
            aria-haspopup="dialog"
            onClick={(event) => {
              if (!page || !clockSample) return;
              openEditor(event.currentTarget, {
                kind: "walk-in",
                openedAt:
                  clockSample.serverTime +
                  performance.now() -
                  clockSample.receivedAt,
                clock: clockSample,
                listedDate: page.date,
                timeZone: page.time_zone,
              });
            }}
          >
            Registrar atendimento
          </Button>
          <Button
            disabled={!canWrite || !!editor}
            aria-haspopup="dialog"
            onClick={(event) => {
              if (!page) return;
              openEditor(event.currentTarget, {
                kind: "booking",
                date: page.date,
                timeZone: page.time_zone,
              });
            }}
          >
            Novo agendamento
          </Button>
        </div>
      }
    >
      {editor?.kind === "booking" ? (
        <AgendaBookingModal
          {...dialogProps}
          date={editor.date}
          initialTimeZone={editor.timeZone}
          origin={editor.origin}
          professionalId={professionalId}
          onConfirmed={({ appointment, time_zone: timeZone }) => {
            refreshAlerts();
            acceptRecord({ kind: "appointment", item: appointment }, timeZone);
          }}
        />
      ) : null}
      {editor?.kind === "walk-in" ? (
        <AgendaWalkInModal
          {...dialogProps}
          openedAt={editor.openedAt}
          clock={editor.clock}
          pendingDraft={walkInDraft}
          onPending={setWalkInDraft}
          listedDate={editor.listedDate}
          initialTimeZone={editor.timeZone}
          professionalId={professionalId}
          onConfirmed={(confirmation) =>
            acceptRecord(
              { kind: "walk-in", item: confirmation.walk_in },
              confirmation.time_zone,
            )
          }
        />
      ) : null}
      {editor?.kind === "walk-in-change" ? (
        <AgendaWalkInChangeModal
          {...dialogProps}
          action={editor.action}
          origin={editor.origin}
          timeZone={editor.timeZone}
          onConfirmed={(item) => acceptChange({ kind: "walk-in", item })}
        />
      ) : null}
      {editor?.kind === "state" ? (
        <AgendaStateModal
          {...dialogProps}
          action={editor.action}
          origin={editor.origin}
          timeZone={editor.timeZone}
          owner={owner}
          onConfirmed={(appointment) => {
            refreshAlerts();
            acceptChange({ kind: "appointment", item: appointment });
          }}
        />
      ) : null}
      {editor?.kind === "history" ? (
        <AgendaHistoryModal {...dialogProps} record={editor.record} />
      ) : null}
      {owner ? (
        <AgendaAlerts
          open={editor?.kind === "alerts"}
          disabled={!!editor}
          revision={alertsRevision}
          triggerRef={bookingTrigger}
          fallbackFocusRef={list}
          onOpen={(trigger) => {
            bookingTrigger.current = trigger;
            setEditor({ kind: "alerts" });
          }}
          onClose={closeEditor}
          onLocate={locateAlert}
          onSessionRefused={onSessionRefused}
        />
      ) : null}
      <div className={styles.filters}>
        <div className={styles.dateControls}>
          <TextField
            label="Data"
            type="date"
            value={dateDraft ?? query.date ?? defaultDate}
            onBlur={() => setDateDraft(undefined)}
            onChange={(event) => {
              const date = event.currentTarget.value;
              if (!isBookingDate(date) || date < minimumTypedDate) {
                setDateDraft(date);
                return;
              }
              setDateDraft(undefined);
              setQuery({
                professionalId: query.professionalId,
                date,
                offset: FIRST_PAGE_OFFSET,
              });
            }}
          />
          <Button
            variant="secondary"
            onClick={() => {
              setDateDraft(undefined);
              setQuery({
                professionalId: query.professionalId,
                offset: FIRST_PAGE_OFFSET,
              });
            }}
          >
            Hoje
          </Button>
        </div>
        {owner ? (
          <AgendaProfessionalFilter
            selected={selection}
            onSelect={(professional) => {
              setSelection(professional);
              setQuery({
                date: query.date ?? page?.date,
                professionalId: professional?.id,
                offset: FIRST_PAGE_OFFSET,
              });
            }}
          />
        ) : null}
      </div>
      {readOnly || (page && !page.can_write) ? (
        <Feedback title="Modo somente leitura" variant="warning">
          Você pode consultar a agenda. O acesso do estabelecimento está
          expirado.
        </Feedback>
      ) : null}
      {page &&
      query.appointmentId &&
      !page.appointments.some((item) => item.id === query.appointmentId) ? (
        <Feedback title="Agendamento fora desta lista" variant="warning">
          Confira a data e o profissional selecionados.
        </Feedback>
      ) : null}
      <RecordListPanel
        ref={list}
        title="Agenda do dia"
        label="Agenda do dia"
        paginationLabel="Páginas da agenda"
        view={
          page
            ? {
                status: "success",
                page: { ...page, items: agendaRecords(page) },
              }
            : { status: current?.status === "error" ? "error" : "loading" }
        }
        busy={false}
        messages={{
          loading: "Carregando agenda…",
          empty: "Nenhum agendamento ou atendimento neste dia.",
          errorTitle: "Não foi possível consultar a agenda",
          errorDescription: "Verifique sua conexão e tente novamente.",
        }}
        getKey={({ item }) => item.id}
        renderItem={recordRow}
        onRefresh={refreshAgenda}
        onPageChange={selectAgendaPage}
      />
    </OwnerPanelPage>
  );
}
