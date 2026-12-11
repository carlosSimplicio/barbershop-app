import type { ReactNode, RefObject } from "react";

import { Button, Feedback, Modal, ModalActions } from "@/components/ui";

import styles from "./agenda-workspace.module.css";
import type { AgendaChange } from "./use-agenda-change";

export type AgendaChangeDialogProps = {
  messages: {
    title: string;
    pending: string;
    success: string;
    confirmed: string;
    error: string;
    changed: string;
    stale: string;
  };
  description: string;
  change: Pick<AgendaChange, "outcome" | "submitting" | "isPending">;
  canWrite: boolean;
  canConfirm: boolean;
  triggerRef: RefObject<HTMLButtonElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onClose: () => void;
  onSubmit: () => void;
  onRefreshAgenda: () => void;
  children: ReactNode;
};

/** Presents the form, refusals and confirmation shared by changes to agenda records. */
export function AgendaChangeDialog({
  messages,
  description,
  change: { outcome, submitting, isPending },
  canWrite,
  canConfirm,
  triggerRef,
  fallbackFocusRef,
  onClose,
  onSubmit,
  onRefreshAgenda,
  children,
}: AgendaChangeDialogProps) {
  function close() {
    if (!isPending()) onClose();
  }

  return (
    <Modal
      open
      title={messages.title}
      description={description}
      onClose={close}
      closeDisabled={submitting}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      {outcome === "confirmed" ? (
        <>
          <Feedback variant="success" title={messages.success}>
            {messages.confirmed}
          </Feedback>
          <ModalActions>
            <Button variant="secondary" onClick={close}>
              Fechar
            </Button>
          </ModalActions>
        </>
      ) : (
        <form
          onSubmit={(event) => {
            event.preventDefault();
            onSubmit();
          }}
          className={styles.bookingForm}
        >
          {children}
          {!canWrite ? (
            <Feedback variant="warning" title="Modo somente leitura">
              O acesso do estabelecimento está expirado.
            </Feedback>
          ) : null}
          {outcome === "error" ? (
            <Feedback variant="error" title={messages.error}>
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
              title={messages.changed}
              action={
                <Button variant="secondary" onClick={onRefreshAgenda}>
                  Atualizar agenda
                </Button>
              }
            >
              {messages.stale}
            </Feedback>
          ) : null}
          <ModalActions>
            <Button variant="secondary" onClick={close} disabled={submitting}>
              Voltar
            </Button>
            <Button type="submit" disabled={!canConfirm}>
              {submitting ? messages.pending : "Confirmar"}
            </Button>
          </ModalActions>
        </form>
      )}
    </Modal>
  );
}
