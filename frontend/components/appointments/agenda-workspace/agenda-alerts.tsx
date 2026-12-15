"use client";

import { useEffect, useEffectEvent, useState } from "react";
import type { RefObject } from "react";

import {
  Button,
  Feedback,
  Modal,
  ModalActions,
  RecordListPanel,
  RecordSummary,
} from "@/components/ui";
import { DEFAULT_PAGE_SIZE, FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  listAgendaAlerts,
  type AgendaAlert,
  type AgendaAlertsPage,
} from "@/lib/appointments/agenda-api";
import {
  agendaTimeFormatters,
  isAgendaAppointment,
  isAgendaTimeZone,
  maximumTimerDelay,
} from "@/lib/appointments/agenda-display";
import { isBookingInstant, isRecord } from "@/lib/establishment/public-booking";

type AgendaAlertsProps = {
  open: boolean;
  disabled: boolean;
  revision: number;
  triggerRef: RefObject<HTMLButtonElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onOpen: (trigger: HTMLButtonElement) => void;
  onClose: () => void;
  onLocate: (alert: AgendaAlert, timeZone: string) => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
};

type AlertRead = {
  query: { offset: number };
  revision: number;
  page?: AgendaAlertsPage;
};

export function AgendaAlerts({
  open,
  disabled,
  revision,
  triggerRef,
  fallbackFocusRef,
  onOpen,
  onClose,
  onLocate,
  onSessionRefused,
}: AgendaAlertsProps) {
  const [query, setQuery] = useState({ offset: FIRST_PAGE_OFFSET });
  const [read, setRead] = useState<AlertRead>();
  const current =
    read?.query === query && read.revision === revision ? read : undefined;
  // Keep the list mounted during same-page refreshes so clicks and focus survive.
  const page =
    read?.revision === revision && read.query.offset === query.offset
      ? read.page
      : undefined;
  const bannerPage = current ? page : read?.page;
  const hasExpiredAccessAlerts = bannerPage?.items.some(
    (item) => item.access_expired,
  );
  const settled = current !== undefined;
  const format = page && agendaTimeFormatters(page.time_zone);
  const sessionRefused = useEffectEvent(onSessionRefused);

  useEffect(() => {
    const controller = new AbortController();
    void listAgendaAlerts(query.offset, controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        const requiresPassword =
          response.state === "error" &&
          response.error.code === "password_change_required";
        if (response.status === 401 || requiresPassword) {
          sessionRefused(requiresPassword);
          return;
        }
        const data =
          response.state === "success" &&
          response.status === 200 &&
          isAgendaAlertsPage(response.data, query.offset)
            ? response.data
            : undefined;
        if (
          data &&
          data.items.length === 0 &&
          query.offset > FIRST_PAGE_OFFSET
        ) {
          setQuery({
            offset: Math.max(FIRST_PAGE_OFFSET, query.offset - data.limit),
          });
          return;
        }
        setRead({ query, revision, page: data });
      })
      .catch(() => {
        if (!controller.signal.aborted) setRead({ query, revision });
      });
    return () => controller.abort();
  }, [query, revision]);

  useEffect(() => {
    const first = page?.items.find((item) => !item.access_expired);
    if (!page || !first) return;
    // Use elapsed time from the eligibility check even if the browser clock is skewed.
    const delay =
      Date.parse(first.appointment.starts_at) - Date.parse(page.as_of);
    const timeout = setTimeout(
      () => setQuery((previous) => ({ ...previous })),
      Math.max(1, Math.min(delay, maximumTimerDelay)),
    );
    return () => clearTimeout(timeout);
  }, [page]);

  useEffect(() => {
    if (!settled) return;
    function refreshWhileVisible() {
      if (document.visibilityState === "visible") {
        setQuery((previous) => ({ ...previous }));
      }
    }
    window.addEventListener("focus", refreshWhileVisible);
    document.addEventListener("visibilitychange", refreshWhileVisible);
    return () => {
      window.removeEventListener("focus", refreshWhileVisible);
      document.removeEventListener("visibilitychange", refreshWhileVisible);
    };
  }, [settled]);

  function refresh() {
    setQuery((previous) => ({ ...previous }));
  }

  return (
    <>
      {bannerPage?.items.length ? (
        <Feedback
          variant="warning"
          title={
            hasExpiredAccessAlerts
              ? "Agendamentos para revisar"
              : "Agendamentos com itens inativos"
          }
          action={
            <Button
              variant="secondary"
              aria-haspopup="dialog"
              disabled={disabled}
              onClick={(event) => {
                setQuery({ offset: FIRST_PAGE_OFFSET });
                onOpen(event.currentTarget);
              }}
            >
              Ver alertas
            </Button>
          }
        >
          {hasExpiredAccessAlerts
            ? "Há reservas que passaram enquanto o acesso estava expirado."
            : "As reservas continuam agendadas."}
        </Feedback>
      ) : current && !page && !open ? (
        <Feedback
          variant="error"
          title="Não foi possível carregar os alertas"
          action={
            <Button variant="secondary" onClick={refresh}>
              Tentar novamente
            </Button>
          }
        >
          A consulta da agenda diária continua disponível.
        </Feedback>
      ) : null}
      {open ? (
        <Modal
          open
          title="Alertas da Agenda"
          onClose={onClose}
          returnFocusRef={triggerRef}
          fallbackFocusRef={fallbackFocusRef}
        >
          <RecordListPanel
            title="Reservas afetadas"
            label="Reservas afetadas"
            paginationLabel="Páginas de alertas"
            view={
              page
                ? { status: "success", page }
                : { status: current ? "error" : "loading" }
            }
            busy={false}
            messages={{
              loading: "Carregando alertas…",
              empty: "Nenhuma reserva afetada.",
              errorTitle: "Não foi possível carregar os alertas",
              errorDescription: "Tente consultar os alertas novamente.",
            }}
            getKey={(item) => item.appointment.id}
            renderItem={(item) => {
              if (!page || !format) return null;
              const { appointment } = item;
              const start = new Date(appointment.starts_at);
              const interval = `${format.civilDate.format(start)} às ${format.time.format(start)}`;
              return (
                <RecordSummary
                  title={appointment.client_name}
                  actions={
                    <Button
                      variant="secondary"
                      aria-label={`Abrir dia de ${appointment.client_name}, ${interval}`}
                      onClick={() => onLocate(item, page.time_zone)}
                    >
                      Abrir dia
                    </Button>
                  }
                >
                  <time dateTime={appointment.starts_at}>{interval}</time>
                  <span>
                    {appointment.service_name} · {appointment.professional_name}
                  </span>
                  {item.service_inactive ? <span>Serviço inativo</span> : null}
                  {item.professional_inactive ? (
                    <span>Profissional inativo</span>
                  ) : null}
                  {item.access_expired && (
                    <span>Horário durante a expiração do acesso</span>
                  )}
                </RecordSummary>
              );
            }}
            onRefresh={refresh}
            onPageChange={(offset) => setQuery({ offset })}
          />
          <ModalActions>
            <Button variant="secondary" onClick={onClose}>
              Fechar
            </Button>
          </ModalActions>
        </Modal>
      ) : null}
    </>
  );
}

function isAgendaAlertsPage(
  value: unknown,
  offset: number,
): value is AgendaAlertsPage {
  if (!isRecord(value) || !isBookingInstant(value.as_of)) return false;
  const asOf = Date.parse(value.as_of);
  return (
    isAgendaTimeZone(value.time_zone) &&
    value.limit === DEFAULT_PAGE_SIZE &&
    value.offset === offset &&
    typeof value.has_more === "boolean" &&
    Array.isArray(value.items) &&
    value.items.length <= DEFAULT_PAGE_SIZE &&
    value.items.every((item: unknown) => isAgendaAlert(item, asOf))
  );
}

function isAgendaAlert(item: unknown, asOf: number): boolean {
  if (
    !isRecord(item) ||
    typeof item.service_inactive !== "boolean" ||
    typeof item.professional_inactive !== "boolean" ||
    typeof item.access_expired !== "boolean" ||
    !isAgendaAppointment(item.appointment) ||
    item.appointment.state !== "scheduled"
  )
    return false;
  const start = Date.parse(item.appointment.starts_at);
  const inactive = item.service_inactive || item.professional_inactive;
  return item.access_expired ? start <= asOf : inactive && start >= asOf;
}
