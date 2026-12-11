"use client";

import { useState } from "react";

import { SelectField, TextareaField } from "@/components/ui";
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
  agendaInstantLabel,
  isAgendaAppointment,
} from "@/lib/appointments/agenda-display";
import {
  isSameReceipt,
  parseReceiptDraft,
  receiptRequest,
  toReceiptDraft,
  type AgendaReceiptInput,
} from "@/lib/appointments/agenda-receipt";

import {
  AgendaChangeDialog,
  type AgendaChangeDialogProps,
} from "./agenda-change-dialog";
import { AgendaReceiptFields } from "./agenda-receipt-fields";
import { useAgendaChange } from "./use-agenda-change";

export type AgendaStateAction =
  | "cancellation"
  | "no-show"
  | "completion"
  | "completion-correction"
  | "completion-void"
  | "state-correction";

type AgendaCorrectionTarget = AgendaStateCorrectionInput["target_state"];

type AgendaStateModalProps = Pick<
  AgendaChangeDialogProps,
  "canWrite" | "triggerRef" | "fallbackFocusRef" | "onClose" | "onRefreshAgenda"
> & {
  action: AgendaStateAction;
  origin: AgendaAppointment;
  timeZone: string;
  owner: boolean;
  onConfirmed: (appointment: AgendaAppointment) => void;
  onReadOnly: () => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
};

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
  onConfirmed,
  onReadOnly,
  onSessionRefused,
  ...dialogProps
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
  const change = useAgendaChange({ onReadOnly, onSessionRefused });
  const { outcome, clearOutcome, submitting } = change;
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

  function submit() {
    if (!canConfirm) return;
    void change.submit(
      (signal) =>
        sendStateChange(action, origin, { reason, target, receipt }, signal),
      ({ appointment }) => {
        if (
          !isAgendaAppointment(appointment) ||
          appointment.id !== origin.id ||
          appointment.state !== (correction ? target : details.expectedState) ||
          (requiresReceipt &&
            !isSameReceipt(appointment.completion, receipt)) ||
          (appointment.completion?.voided_at !== undefined) !==
            (action === "completion-void")
        )
          return false;
        setReason("");
        onConfirmed(appointment);
        return true;
      },
    );
  }

  return (
    <AgendaChangeDialog
      {...dialogProps}
      messages={{
        ...details,
        confirmed: "A reserva continua na lista da agenda.",
        changed: "O agendamento mudou.",
      }}
      description={`${origin.client_name} · ${origin.service_name} · ${agendaInstantLabel(origin.starts_at, timeZone)}`}
      change={change}
      canWrite={canWrite}
      canConfirm={canConfirm}
      onSubmit={submit}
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
            clearOutcome();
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
            clearOutcome();
          }}
        />
      ) : null}
      {action === "completion-void" ? (
        <p>
          Valor e comissão deixam de compor os totais. A anulação não pode ser
          desfeita e não faz reembolso ao cliente.
        </p>
      ) : null}
      {voidsRecord ? (
        <p>
          O registro financeiro deste atendimento será anulado, sem reembolso ao
          cliente.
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
    </AgendaChangeDialog>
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
