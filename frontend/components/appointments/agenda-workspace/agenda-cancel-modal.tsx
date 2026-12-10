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
  type AgendaAppointment,
} from "@/lib/appointments/agenda-api";
import {
  agendaTimeFormatters,
  isAgendaAppointment,
} from "@/lib/appointments/agenda-display";

import styles from "./agenda-workspace.module.css";

type AgendaCancelModalProps = {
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

type CancellationResult = "error" | "stale" | "confirmed";

export function AgendaCancelModal({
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
}: AgendaCancelModalProps) {
  const [reason, setReason] = useState("");
  const [outcome, setOutcome] = useState<CancellationResult>();
  const { begin, submitting, isPending } = useMutationRequest();
  const canConfirm =
    canWrite &&
    !submitting &&
    outcome !== "stale" &&
    reason.trim().length > 0 &&
    !reason.includes("\0");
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
      const result = await cancelAgendaBooking(
        origin.id,
        { version: origin.version, reason },
        request.signal,
      );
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
        result.data.appointment.state === "canceled"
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
      title="Cancelar agendamento"
      description={`${origin.client_name} · ${origin.service_name} · ${format.civilDate.format(start)} às ${format.time.format(start)}`}
      onClose={close}
      closeDisabled={submitting}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      {outcome === "confirmed" ? (
        <>
          <Feedback variant="success" title="Agendamento cancelado">
            A reserva continua no histórico da Agenda.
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
          <TextareaField
            label="Justificativa"
            value={reason}
            disabled={submitting || !canWrite || outcome === "stale"}
            onChange={(event) => setReason(event.currentTarget.value)}
            required
          />
          {!canWrite ? (
            <Feedback variant="warning" title="Modo somente leitura">
              O acesso do estabelecimento está expirado.
            </Feedback>
          ) : null}
          {outcome === "error" ? (
            <Feedback
              variant="error"
              title="Não foi possível cancelar o agendamento."
            >
              Confira os dados e tente novamente.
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
              Carregue a versão atual para cancelar.
            </Feedback>
          ) : null}
          <ModalActions>
            <Button variant="secondary" onClick={close} disabled={submitting}>
              Voltar
            </Button>
            <Button type="submit" disabled={!canConfirm}>
              {submitting ? "Cancelando…" : "Confirmar"}
            </Button>
          </ModalActions>
        </form>
      )}
    </Modal>
  );
}
