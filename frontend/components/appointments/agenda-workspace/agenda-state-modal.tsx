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
  correctAgendaCompletion,
  correctAgendaState,
  markAgendaNoShow,
  voidAgendaCompletion,
  type AgendaAppointment,
  type AgendaStateCorrectionInput,
} from "@/lib/appointments/agenda-api";
import {
  agendaStates,
  agendaTimeFormatters,
  isAgendaAppointment,
} from "@/lib/appointments/agenda-display";
import {
  isSameReceipt,
  parseReceiptDraft,
  receiptRequest,
  toReceiptDraft,
  type AgendaReceiptInput,
} from "@/lib/appointments/agenda-receipt";

import { AgendaReceiptFields } from "./agenda-receipt-fields";
import styles from "./agenda-workspace.module.css";

export type AgendaStateAction =
  | "cancellation"
  | "no-show"
  | "completion"
  | "completion-correction"
  | "completion-void"
  | "state-correction";

type AgendaCorrectionTarget = AgendaStateCorrectionInput["target_state"];

type AgendaStateModalProps = {
  action: AgendaStateAction;
  origin: AgendaAppointment;
  timeZone: string;
  owner: boolean;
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

type StateChangeInput = {
  reason: string;
  target?: AgendaCorrectionTarget;
  receipt?: AgendaReceiptInput;
};

const correctionTargets: readonly AgendaCorrectionTarget[] = [
  "scheduled",
  "completed",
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
  "completion-correction": {
    title: "Corrigir valor do atendimento",
    success: "Atendimento corrigido",
    error: "Não foi possível corrigir o atendimento.",
    stale: "Carregue a versão atual antes de corrigir o atendimento.",
    pending: "Corrigindo…",
    expectedState: "completed",
  },
  "completion-void": {
    title: "Anular registro financeiro",
    success: "Registro anulado",
    error: "Não foi possível anular o registro.",
    stale: "Carregue a versão atual antes de anular o registro.",
    pending: "Anulando…",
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
  owner,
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
  const recorded =
    action === "completion-correction" ? origin.completion : undefined;
  const [receiptDraft, setReceiptDraft] = useState(() =>
    toReceiptDraft(
      recorded?.charged_amount_cents ?? origin.price_cents ?? 0,
      recorded?.payment_method,
    ),
  );
  const [outcome, setOutcome] = useState<StateChangeResult>();
  const { begin, submitting, isPending } = useMutationRequest();
  const details = stateActions[action];
  const correction = action === "state-correction";
  const requiresReason = action !== "completion" && action !== "no-show";
  const requiresReceipt =
    action === "completion" ||
    action === "completion-correction" ||
    target === "completed";
  const receipt = requiresReceipt ? parseReceiptDraft(receiptDraft) : undefined;
  const voidsRecord =
    correction &&
    origin.state === "completed" &&
    !origin.completion?.voided_at &&
    !!target;
  const fieldsDisabled = submitting || !canWrite || outcome === "stale";
  const canConfirm =
    canWrite &&
    !submitting &&
    outcome !== "stale" &&
    (!correction || !!target) &&
    (!requiresReceipt || !!receipt) &&
    !isSameReceipt(receipt, recorded) &&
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
      const result = await sendStateChange(
        action,
        origin,
        { reason, target, receipt },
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
        (!requiresReceipt || isSameReceipt(appointment.completion, receipt)) &&
        (appointment.completion?.voided_at !== undefined) ===
          (action === "completion-void")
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
                    (state) => state === value && canCorrectTo(origin, state),
                  ),
                );
                setOutcome(undefined);
              }}
              required
            >
              <option value="">Selecione</option>
              {correctionTargets
                .filter((state) => canCorrectTo(origin, state))
                .map((state) => (
                  <option key={state} value={state}>
                    {agendaStates[state]}
                  </option>
                ))}
            </SelectField>
          ) : null}
          {requiresReceipt ? (
            <AgendaReceiptFields
              draft={receiptDraft}
              editableAmount={owner}
              disabled={fieldsDisabled}
              onChange={(draft) => {
                setReceiptDraft(draft);
                setOutcome(undefined);
              }}
            />
          ) : null}
          {action === "completion-void" ? (
            <p>
              Valor e comissão deixam de compor os totais. A anulação não pode
              ser desfeita e não faz reembolso ao cliente.
            </p>
          ) : null}
          {voidsRecord ? (
            <p>
              O registro financeiro deste atendimento será anulado, sem
              reembolso ao cliente.
            </p>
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

function canCorrectTo(
  origin: AgendaAppointment,
  target: AgendaCorrectionTarget,
) {
  if (target === origin.state) return false;
  // A completed appointment has already started, so its slot cannot be restored.
  if (target === "scheduled") return origin.state !== "completed";
  return target !== "completed" || origin.price_cents !== undefined;
}

function sendStateChange(
  action: AgendaStateAction,
  origin: AgendaAppointment,
  { reason, target, receipt }: StateChangeInput,
  signal: AbortSignal,
) {
  const { id, version, price_cents: priceCents } = origin;
  const receiptFields = receipt && receiptRequest(receipt, priceCents);
  switch (action) {
    case "cancellation":
      return cancelAgendaBooking(id, { version, reason }, signal);
    case "no-show":
      return markAgendaNoShow(id, { version }, signal);
    case "completion":
      return completeAgendaBooking(id, { version, ...receiptFields }, signal);
    case "completion-correction":
      if (!receipt) throw new Error("A receipt correction requires a receipt.");
      return correctAgendaCompletion(
        id,
        { version, ...receipt, reason },
        signal,
      );
    case "completion-void":
      return voidAgendaCompletion(id, { version, reason }, signal);
    case "state-correction":
      if (!target) throw new Error("A state correction requires a target.");
      return correctAgendaState(
        id,
        { version, target_state: target, ...receiptFields, reason },
        signal,
      );
  }
}
