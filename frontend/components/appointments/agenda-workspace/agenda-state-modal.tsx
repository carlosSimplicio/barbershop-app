"use client";

import { useState } from "react";
import type { FormEvent, RefObject } from "react";

import {
  Button,
  Feedback,
  Modal,
  ModalActions,
  SelectField,
  TextareaField,
} from "@/components/ui";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import {
  cancelAgendaBooking,
  completeAgendaBooking,
  correctAgendaState,
  markAgendaNoShow,
  type AgendaAppointment,
  type AgendaPaymentMethod,
  type AgendaStateCorrectionInput,
} from "@/lib/appointments/agenda-api";
import {
  agendaPaymentMethods,
  agendaStates,
  agendaTimeFormatters,
  isAgendaAppointment,
  isAgendaPaymentMethod,
} from "@/lib/appointments/agenda-display";
import { formatOfferingPrice } from "@/lib/catalog/money";

import styles from "./agenda-workspace.module.css";

export type AgendaStateAction =
  "cancellation" | "no-show" | "completion" | "state-correction";

type AgendaCorrectionTarget = AgendaStateCorrectionInput["target_state"];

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

type StateChangeResult =
  "error" | "stale" | "not-started" | "slot-unavailable" | "confirmed";

const correctionTargets: readonly AgendaCorrectionTarget[] = [
  "scheduled",
  "canceled",
  "no_show",
];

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
  completion: {
    title: "Concluir atendimento",
    success: "Atendimento concluído",
    error: "Não foi possível concluir o atendimento.",
    stale: "Carregue a versão atual para concluir.",
    pending: "Concluindo…",
    expectedState: "completed",
  },
  "state-correction": {
    title: "Corrigir estado do agendamento",
    success: "Estado corrigido",
    error: "Não foi possível corrigir o estado do agendamento.",
    stale: "Carregue a versão atual antes de corrigir o estado.",
    pending: "Corrigindo…",
    expectedState: undefined,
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
  const [target, setTarget] = useState<AgendaCorrectionTarget>();
  const [payment, setPayment] = useState<AgendaPaymentMethod>();
  const [outcome, setOutcome] = useState<StateChangeResult>();
  const { begin, submitting, isPending } = useMutationRequest();
  const details = stateActions[action];
  const correction = action === "state-correction";
  const requiresReason = action === "cancellation" || correction;
  const priceCents = action === "completion" ? origin.price_cents : undefined;
  const requiresPayment = priceCents !== undefined && priceCents > 0;
  const fieldsDisabled = submitting || !canWrite || outcome === "stale";
  const canConfirm =
    canWrite &&
    !submitting &&
    outcome !== "stale" &&
    (!correction || !!target) &&
    (!requiresPayment || !!payment) &&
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
      let operation;
      switch (action) {
        case "cancellation":
          operation = cancelAgendaBooking(
            origin.id,
            { version, reason },
            request.signal,
          );
          break;
        case "no-show":
          operation = markAgendaNoShow(origin.id, { version }, request.signal);
          break;
        case "completion":
          operation = completeAgendaBooking(
            origin.id,
            requiresPayment
              ? { version, payment_method: payment }
              : { version },
            request.signal,
          );
          break;
        case "state-correction":
          if (!target) return;
          operation = correctAgendaState(
            origin.id,
            { version, target_state: target, reason },
            request.signal,
          );
          break;
      }
      const result = await operation;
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
        result.error.code === "slot_unavailable"
      ) {
        setOutcome("slot-unavailable");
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
      const appointment =
        result.state === "success" ? result.data?.appointment : undefined;
      if (
        result.status === 200 &&
        isAgendaAppointment(appointment) &&
        appointment.id === origin.id &&
        appointment.state === (correction ? target : details.expectedState) &&
        (action !== "completion" ||
          (appointment.completion &&
            appointment.completion.charged_amount_cents === priceCents &&
            appointment.completion.payment_method === payment))
      ) {
        setOutcome("confirmed");
        setReason("");
        onConfirmed(appointment);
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
          {correction ? (
            <SelectField
              label="Novo estado"
              value={target ?? ""}
              disabled={fieldsDisabled}
              onChange={(event) => {
                const value = event.currentTarget.value;
                setTarget(
                  correctionTargets.find(
                    (state) => state === value && state !== origin.state,
                  ),
                );
                setOutcome(undefined);
              }}
              required
            >
              <option value="">Selecione</option>
              {correctionTargets
                .filter((state) => state !== origin.state)
                .map((state) => (
                  <option key={state} value={state}>
                    {agendaStates[state]}
                  </option>
                ))}
            </SelectField>
          ) : null}
          {priceCents !== undefined ? (
            <p>
              {requiresPayment ? "Valor: " : "Atendimento gratuito: "}
              {formatOfferingPrice(priceCents)}
            </p>
          ) : null}
          {requiresPayment ? (
            <SelectField
              label="Forma de pagamento"
              value={payment ?? ""}
              disabled={fieldsDisabled}
              onChange={(event) => {
                const value = event.currentTarget.value;
                setPayment(isAgendaPaymentMethod(value) ? value : undefined);
                setOutcome(undefined);
              }}
              required
            >
              <option value="">Selecione</option>
              {Object.entries(agendaPaymentMethods).map(([method, label]) => (
                <option key={method} value={method}>
                  {label}
                </option>
              ))}
            </SelectField>
          ) : null}
          {requiresReason ? (
            <TextareaField
              label="Justificativa"
              value={reason}
              disabled={fieldsDisabled}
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
          {outcome === "slot-unavailable" ? (
            <Feedback
              variant="warning"
              title="O horário original está indisponível."
            >
              A restauração exige um horário futuro e disponível.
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
