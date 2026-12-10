"use client";

import { useState } from "react";
import type { FormEvent, RefObject } from "react";

import {
  Button,
  Feedback,
  Modal,
  ModalActions,
  TextareaField,
} from "@/components/ui";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import {
  cancelAgendaBooking,
  markAgendaNoShow,
  type AgendaAppointment,
} from "@/lib/appointments/agenda-api";
import {
  agendaTimeFormatters,
  isAgendaAppointment,
} from "@/lib/appointments/agenda-display";

import styles from "./agenda-workspace.module.css";

export type AgendaStateAction = "cancellation" | "no-show";

type AgendaStateModalProps = {
  action: AgendaStateAction;
  origin: AgendaAppointment;
  timeZone: string;
  canWrite: boolean;
  triggerRef: RefObject<HTMLButtonElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onClose: () => void;
  onConfirmed: (appointment: AgendaAppointment) => void;
  onReadOnly: () => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
  onRefreshAgenda: () => void;
};

type StateChangeResult = "error" | "stale" | "not-started" | "confirmed";

const stateActions = {
  cancellation: {
    title: "Cancelar agendamento",
    success: "Agendamento cancelado",
    error: "Não foi possível cancelar o agendamento.",
    stale: "Carregue a versão atual para cancelar.",
    pending: "Cancelando…",
    expectedState: "canceled",
  },
  "no-show": {
    title: "Registrar não comparecimento",
    success: "Não comparecimento registrado",
    error: "Não foi possível registrar o não comparecimento.",
    stale: "Carregue a versão atual para registrar o não comparecimento.",
    pending: "Registrando…",
    expectedState: "no_show",
  },
} as const;

export function AgendaStateModal({
  action,
  origin,
  timeZone,
  canWrite,
  triggerRef,
  fallbackFocusRef,
  onClose,
  onConfirmed,
  onReadOnly,
  onSessionRefused,
  onRefreshAgenda,
}: AgendaStateModalProps) {
  const [reason, setReason] = useState("");
  const [outcome, setOutcome] = useState<StateChangeResult>();
  const { begin, submitting, isPending } = useMutationRequest();
  const details = stateActions[action];
  const requiresReason = action === "cancellation";
  const canConfirm =
    canWrite &&
    !submitting &&
    outcome !== "stale" &&
    (!requiresReason || (reason.trim().length > 0 && !reason.includes("\0")));
  const format = agendaTimeFormatters(timeZone);
  const start = new Date(origin.starts_at);

  function close() {
    if (!isPending()) onClose();
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!canConfirm) return;
    const request = begin();
    if (!request) return;
    try {
      setOutcome(undefined);
      const version = origin.version;
      const result = requiresReason
        ? await cancelAgendaBooking(
            origin.id,
            { version, reason },
            request.signal,
          )
        : await markAgendaNoShow(origin.id, { version }, request.signal);
      if (request.signal.aborted) return;
      if (
        result.status === 401 ||
        (result.state === "error" &&
          result.error.code === "password_change_required")
      ) {
        onSessionRefused(result.status !== 401);
        return;
      }
      if (result.state === "error" && result.error.code === "read_only") {
        onReadOnly();
        return;
      }
      if (
        result.state === "error" &&
        result.error.code === "appointment_not_started"
      ) {
        setOutcome("not-started");
        return;
      }
      if (
        result.state === "error" &&
        ["appointment_not_found", "appointment_changed"].includes(
          result.error.code,
        )
      ) {
        setOutcome("stale");
        return;
      }
      if (
        result.state === "success" &&
        result.status === 200 &&
        isAgendaAppointment(result.data?.appointment) &&
        result.data.appointment.id === origin.id &&
        result.data.appointment.state === details.expectedState
      ) {
        setOutcome("confirmed");
        setReason("");
        onConfirmed(result.data.appointment);
        return;
      }
      setOutcome("error");
    } catch {
      if (!request.signal.aborted) setOutcome("error");
    } finally {
      request.finish();
    }
  }

  return (
    <Modal
      open
      title={details.title}
      description={`${origin.client_name} · ${origin.service_name} · ${format.civilDate.format(start)} às ${format.time.format(start)}`}
      onClose={close}
      closeDisabled={submitting}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      {outcome === "confirmed" ? (
        <>
          <Feedback variant="success" title={details.success}>
            A reserva continua na lista de agendamentos.
          </Feedback>
          <ModalActions>
            <Button variant="secondary" onClick={close}>
              Fechar
            </Button>
          </ModalActions>
        </>
      ) : (
        <form
          onSubmit={(event) => void submit(event)}
          className={styles.bookingForm}
        >
          {requiresReason ? (
            <TextareaField
              label="Justificativa"
              value={reason}
              disabled={submitting || !canWrite || outcome === "stale"}
              onChange={(event) => setReason(event.currentTarget.value)}
              required
            />
          ) : null}
          {!canWrite ? (
            <Feedback variant="warning" title="Modo somente leitura">
              O acesso do estabelecimento está expirado.
            </Feedback>
          ) : null}
          {outcome === "error" ? (
            <Feedback variant="error" title={details.error}>
              Confira os dados e tente novamente.
            </Feedback>
          ) : null}
          {outcome === "not-started" ? (
            <Feedback
              variant="warning"
              title="O agendamento ainda não começou."
            >
              Tente novamente a partir do horário de início.
            </Feedback>
          ) : null}
          {outcome === "stale" ? (
            <Feedback
              variant="warning"
              title="O agendamento mudou."
              action={
                <Button variant="secondary" onClick={onRefreshAgenda}>
                  Atualizar agenda
                </Button>
              }
            >
              {details.stale}
            </Feedback>
          ) : null}
          <ModalActions>
            <Button variant="secondary" onClick={close} disabled={submitting}>
              Voltar
            </Button>
            <Button type="submit" disabled={!canConfirm}>
              {submitting ? details.pending : "Confirmar"}
            </Button>
          </ModalActions>
        </form>
      )}
    </Modal>
  );
}
