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
  RecordSummary,
  TextField,
} from "@/components/ui";
import {
  listAgenda,
  type AgendaAlert,
  type AgendaAppointment,
  type AgendaBooking,
  type AgendaPage,
  type AgendaQuery,
} from "@/lib/appointments/agenda-api";
import {
  agendaPaymentMethods,
  agendaStates,
  agendaTimeFormatters,
  isAgendaPage,
  maximumTimerDelay,
} from "@/lib/appointments/agenda-display";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  bookingLocalDate,
  isBookingDate,
} from "@/lib/establishment/public-booking";

import { AgendaAlerts } from "./agenda-alerts";
import { AgendaBookingModal } from "./agenda-booking-modal";
import { AgendaHistoryModal } from "./agenda-history-modal";
import {
  AgendaProfessionalFilter,
  type AgendaProfessional,
} from "./agenda-professional-filter";
import { AgendaStateModal, type AgendaStateAction } from "./agenda-state-modal";
import styles from "./agenda-workspace.module.css";

// Native date inputs emit years such as 0002 while the year is being typed.
const minimumTypedDate = "1000-01-01";

type AgendaRead =
  | { status: "error" | "unauthorized" }
  | {
      status: "success";
      page: AgendaPage;
      clockSample?: { serverTime: number; receivedAt: number };
    };

type AgendaWorkspaceProps = {
  owner: boolean;
  professionalId?: string;
};

type AgendaEditor =
  | {
      kind: "booking";
      date: string;
      timeZone: string;
      origin?: AgendaAppointment;
    }
  | {
      kind: "state";
      action: AgendaStateAction;
      timeZone: string;
      origin: AgendaAppointment;
    }
  | { kind: "history"; origin: AgendaAppointment }
  | { kind: "alerts" };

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
            response.data.appointments.some(
              (item) => item.professional_id !== professionalId,
            ))
        ) {
          setRead({ query, result: { status: "error" } });
          return;
        }
        if (
          query.offset !== undefined &&
          query.offset > FIRST_PAGE_OFFSET &&
          response.data.appointments.length === 0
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

  function acceptBooking(booking: AgendaBooking) {
    refreshAlerts();
    if (current?.status !== "success") return;
    const { page } = current;
    const belongsToPage =
      page.date ===
        bookingLocalDate(
          new Date(booking.appointment.starts_at),
          booking.time_zone,
        ) &&
      (!query.professionalId ||
        booking.appointment.professional_id === query.professionalId);
    const alreadyListed = page.appointments.some(
      (item) => item.id === booking.appointment.id,
    );
    if (!belongsToPage && !alreadyListed) return;

    if (page.offset !== FIRST_PAGE_OFFSET || (alreadyListed && page.has_more)) {
      selectAgendaPage(page.offset);
      return;
    }
    const retained = page.appointments.filter(
      (item) => item.id !== booking.appointment.id,
    );
    const ordered = (
      belongsToPage ? [...retained, booking.appointment] : retained
    ).sort(
      (left, right) =>
        Date.parse(left.starts_at) - Date.parse(right.starts_at) ||
        left.id.localeCompare(right.id),
    );
    setRead({
      query,
      result: {
        ...current,
        page: {
          ...page,
          appointments: ordered.slice(0, page.limit),
          has_more: page.has_more || ordered.length > page.limit,
        },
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

  function acceptStateChange(appointment: AgendaAppointment) {
    refreshAlerts();
    setRead((currentRead) => {
      if (
        currentRead?.query !== query ||
        currentRead.result.status !== "success"
      )
        return currentRead;
      const currentPage = currentRead.result.page;
      return {
        query,
        result: {
          ...currentRead.result,
          page: {
            ...currentPage,
            appointments: currentPage.appointments.map((item) =>
              item.id === appointment.id ? appointment : item,
            ),
          },
        },
      };
    });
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

  function appointmentRow(item: AgendaAppointment) {
    if (!formatters || !page) return null;
    const start = new Date(item.starts_at);
    const end = new Date(item.ends_at);
    const { completion } = item;
    const started = clock !== undefined && start.getTime() <= clock;
    const crossesDate =
      formatters.civilDate.format(start) !== formatters.civilDate.format(end);
    return (
      <RecordSummary
        title={item.client_name}
        actions={
          <div className={styles.rowActions}>
            <Button
              ref={
                item.id === query.appointmentId
                  ? locatedAppointmentAction
                  : undefined
              }
              variant="secondary"
              aria-haspopup="dialog"
              aria-label={`Histórico de ${item.client_name}, ${formatters.time.format(start)}`}
              disabled={!!editor}
              onClick={(event) => {
                bookingTrigger.current = event.currentTarget;
                setEditor({
                  kind: "history",
                  origin: item,
                });
              }}
            >
              Histórico
            </Button>
            {item.state === "scheduled" && canWrite ? (
              <>
                <Button
                  variant="secondary"
                  aria-haspopup="dialog"
                  aria-label={`Reagendar ${item.client_name}, ${formatters.time.format(start)}`}
                  disabled={!!editor}
                  onClick={(event) => {
                    bookingTrigger.current = event.currentTarget;
                    setEditor({
                      kind: "booking",
                      date: page.date,
                      timeZone: page.time_zone,
                      origin: item,
                    });
                  }}
                >
                  Reagendar
                </Button>
                <Button
                  variant="secondary"
                  aria-haspopup="dialog"
                  aria-label={`Cancelar agendamento de ${item.client_name}, ${formatters.time.format(start)}`}
                  disabled={!!editor}
                  onClick={(event) => {
                    bookingTrigger.current = event.currentTarget;
                    setEditor({
                      kind: "state",
                      action: "cancellation",
                      timeZone: page.time_zone,
                      origin: item,
                    });
                  }}
                >
                  Cancelar
                </Button>
                {started && item.price_cents !== undefined ? (
                  <Button
                    variant="secondary"
                    aria-haspopup="dialog"
                    aria-label={`Concluir atendimento de ${item.client_name}, ${formatters.time.format(start)}`}
                    disabled={!!editor}
                    onClick={(event) => {
                      bookingTrigger.current = event.currentTarget;
                      setEditor({
                        kind: "state",
                        action: "completion",
                        timeZone: page.time_zone,
                        origin: item,
                      });
                    }}
                  >
                    Concluir
                  </Button>
                ) : null}
                {started ? (
                  <Button
                    variant="secondary"
                    aria-haspopup="dialog"
                    aria-label={`Não compareceu: ${item.client_name}, ${formatters.time.format(start)}`}
                    disabled={!!editor}
                    onClick={(event) => {
                      bookingTrigger.current = event.currentTarget;
                      setEditor({
                        kind: "state",
                        action: "no-show",
                        timeZone: page.time_zone,
                        origin: item,
                      });
                    }}
                  >
                    Não compareceu
                  </Button>
                ) : null}
              </>
            ) : owner &&
              canWrite &&
              (item.state === "canceled" || item.state === "no_show") ? (
              <Button
                variant="secondary"
                aria-haspopup="dialog"
                aria-label={`Corrigir estado de ${item.client_name}, ${formatters.time.format(start)}`}
                disabled={!!editor}
                onClick={(event) => {
                  bookingTrigger.current = event.currentTarget;
                  setEditor({
                    kind: "state",
                    action: "state-correction",
                    timeZone: page.time_zone,
                    origin: item,
                  });
                }}
              >
                Corrigir estado
              </Button>
            ) : null}
          </div>
        }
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
        {completion ? (
          <>
            <span>
              Valor: {formatOfferingPrice(completion.charged_amount_cents)}
              {completion.payment_method
                ? ` · ${agendaPaymentMethods[completion.payment_method]}`
                : ""}
            </span>
            <span>
              Comissão:{" "}
              {formatOfferingPrice(completion.commission_amount_cents)}
            </span>
          </>
        ) : null}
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
            disabled={!canWrite || !!editor}
            aria-haspopup="dialog"
            onClick={(event) => {
              if (page && canWrite) {
                bookingTrigger.current = event.currentTarget;
                setEditor({
                  kind: "booking",
                  date: page.date,
                  timeZone: page.time_zone,
                });
              }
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
          onConfirmed={acceptBooking}
        />
      ) : null}
      {editor?.kind === "state" ? (
        <AgendaStateModal
          {...dialogProps}
          action={editor.action}
          origin={editor.origin}
          timeZone={editor.timeZone}
          onConfirmed={acceptStateChange}
        />
      ) : null}
      {editor?.kind === "history" ? (
        <AgendaHistoryModal {...dialogProps} origin={editor.origin} />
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
          Você pode consultar os agendamentos. O acesso do estabelecimento está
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
        onRefresh={refreshAgenda}
        onPageChange={selectAgendaPage}
      />
    </OwnerPanelPage>
  );
}
