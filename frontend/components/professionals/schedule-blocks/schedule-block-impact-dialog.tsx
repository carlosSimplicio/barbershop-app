"use client";

import { useEffect, useRef, type ReactNode, type RefObject } from "react";

import { Button, Modal, ModalActions, TextareaField } from "@/components/ui";
import type {
  ScheduleBlockImpact,
  ScheduleBlockImpactConfirmation,
} from "@/lib/professionals/schedule-blocks-api";

type Props = {
  impact: ScheduleBlockImpact;
  collectingReason: boolean;
  justification: string;
  disabled: boolean;
  submitting: boolean;
  notice: ReactNode;
  returnFocusRef: RefObject<HTMLButtonElement | null>;
  fallbackFocusRef?: RefObject<HTMLElement | null>;
  onClose: () => void;
  onRequestReason: () => void;
  onJustificationChange: (value: string) => void;
  onConfirm: (confirmation: ScheduleBlockImpactConfirmation) => void;
};

export function ScheduleBlockImpactDialog({
  impact,
  collectingReason,
  justification,
  disabled,
  submitting,
  notice,
  returnFocusRef,
  fallbackFocusRef,
  onClose,
  onRequestReason,
  onJustificationChange,
  onConfirm,
}: Props) {
  const justificationField = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (collectingReason) justificationField.current?.focus();
  }, [collectingReason]);
  const amount =
    impact.count === 1
      ? "1 agendamento será afetado"
      : `${impact.count} agendamentos serão afetados`;
  const locked = disabled || submitting;
  return (
    <Modal
      open
      title="Agendamentos afetados"
      onClose={onClose}
      closeDisabled={submitting}
      returnFocusRef={returnFocusRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      <p role="status">{amount}.</p>
      {collectingReason ? (
        <TextareaField
          ref={justificationField}
          label="Justificativa"
          hint="Obrigatória para cancelar os agendamentos."
          rows={3}
          value={justification}
          disabled={locked}
          onChange={(event) => onJustificationChange(event.target.value)}
        />
      ) : (
        <p>
          Escolha se deseja manter ou cancelar as reservas. O bloqueio impede
          novas reservas no intervalo.
        </p>
      )}
      {notice}
      <ModalActions compactOnNarrowScreens>
        <Button variant="secondary" disabled={submitting} onClick={onClose}>
          Voltar
        </Button>
        {collectingReason ? (
          <Button
            disabled={locked || !justification.trim()}
            onClick={() =>
              onConfirm({
                reference: impact.reference,
                decision: "cancel_all",
                justification: justification.trim(),
              })
            }
          >
            {submitting ? "Salvando…" : "Cancelar todas"}
          </Button>
        ) : (
          <>
            <Button
              disabled={locked}
              onClick={() =>
                onConfirm({ reference: impact.reference, decision: "keep_all" })
              }
            >
              {submitting ? "Salvando…" : "Manter todas"}
            </Button>
            <Button
              variant="secondary"
              disabled={locked}
              onClick={onRequestReason}
            >
              Cancelar todas
            </Button>
          </>
        )}
      </ModalActions>
    </Modal>
  );
}
