"use client";

import { useState } from "react";

import { TextareaField } from "@/components/ui";
import {
  correctWalkIn,
  voidWalkIn,
  type AgendaWalkIn,
} from "@/lib/appointments/agenda-api";
import {
  agendaInstantLabel,
  isAgendaWalkIn,
  walkInClientLabel,
} from "@/lib/appointments/agenda-display";
import {
  isSameReceipt,
  parseReceiptDraft,
  toReceiptDraft,
} from "@/lib/appointments/agenda-receipt";

import {
  AgendaChangeDialog,
  type AgendaChangeDialogProps,
} from "./agenda-change-dialog";
import { AgendaReceiptFields } from "./agenda-receipt-fields";
import { useAgendaChange } from "./use-agenda-change";

export type AgendaWalkInAction = "correction" | "void";

type AgendaWalkInChangeModalProps = Pick<
  AgendaChangeDialogProps,
  "canWrite" | "triggerRef" | "fallbackFocusRef" | "onClose" | "onRefreshAgenda"
> & {
  action: AgendaWalkInAction;
  origin: AgendaWalkIn;
  timeZone: string;
  onConfirmed: (walkIn: AgendaWalkIn) => void;
  onReadOnly: () => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
};

const sharedMessages = {
  confirmed: "O atendimento continua na lista da agenda.",
  changed: "O atendimento mudou.",
};

const walkInActions = {
  correction: {
    ...sharedMessages,
    title: "Corrigir valor do atendimento",
    success: "Atendimento corrigido",
    error: "Não foi possível corrigir o atendimento.",
    stale: "Carregue a versão atual antes de corrigir o atendimento.",
    pending: "Corrigindo…",
  },
  void: {
    ...sharedMessages,
    title: "Anular atendimento",
    success: "Atendimento anulado",
    error: "Não foi possível anular o atendimento.",
    stale: "Carregue a versão atual antes de anular o atendimento.",
    pending: "Anulando…",
  },
} satisfies Record<AgendaWalkInAction, AgendaChangeDialogProps["messages"]>;

export function AgendaWalkInChangeModal({
  action,
  origin,
  timeZone,
  canWrite,
  onConfirmed,
  onReadOnly,
  onSessionRefused,
  ...dialogProps
}: AgendaWalkInChangeModalProps) {
  const { completion } = origin;
  const [reason, setReason] = useState("");
  const [receiptDraft, setReceiptDraft] = useState(() =>
    toReceiptDraft(completion.charged_amount_cents, completion.payment_method),
  );
  const change = useAgendaChange({ onReadOnly, onSessionRefused });
  const { outcome, clearOutcome, submitting } = change;
  const voiding = action === "void";
  const receipt = voiding ? undefined : parseReceiptDraft(receiptDraft);
  const fieldsDisabled = submitting || !canWrite || outcome === "stale";
  const canConfirm =
    !fieldsDisabled &&
    (voiding || (!!receipt && !isSameReceipt(receipt, completion))) &&
    reason.trim().length > 0 &&
    !reason.includes("\0");

  function submit() {
    if (!canConfirm) return;
    const { id, version } = origin;
    void change.submit(
      (signal) =>
        receipt
          ? correctWalkIn(id, { version, ...receipt, reason }, signal)
          : voidWalkIn(id, { version, reason }, signal),
      ({ walk_in: walkIn }) => {
        if (
          !isAgendaWalkIn(walkIn) ||
          walkIn.id !== id ||
          !isSameReceipt(walkIn.completion, receipt ?? completion) ||
          (walkIn.completion.voided_at !== undefined) !== voiding
        )
          return false;
        setReason("");
        onConfirmed(walkIn);
        return true;
      },
    );
  }

  return (
    <AgendaChangeDialog
      {...dialogProps}
      messages={walkInActions[action]}
      description={`${walkInClientLabel(origin)} · ${origin.service_name} · ${agendaInstantLabel(origin.occurred_at, timeZone)}`}
      change={change}
      canWrite={canWrite}
      canConfirm={canConfirm}
      onSubmit={submit}
    >
      {voiding ? (
        <p>
          Valor e comissão deixam de compor os totais. A anulação não pode ser
          desfeita e não faz reembolso ao cliente. Para mudar serviço,
          profissional, horário ou cliente, anule e registre novamente.
        </p>
      ) : (
        <AgendaReceiptFields
          draft={receiptDraft}
          editableAmount
          disabled={fieldsDisabled}
          onChange={(draft) => {
            setReceiptDraft(draft);
            clearOutcome();
          }}
        />
      )}
      <TextareaField
        label="Justificativa"
        value={reason}
        disabled={fieldsDisabled}
        onChange={(event) => setReason(event.currentTarget.value)}
        required
      />
    </AgendaChangeDialog>
  );
}
