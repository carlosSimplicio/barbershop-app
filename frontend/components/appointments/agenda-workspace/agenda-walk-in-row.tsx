import { Button, RecordSummary } from "@/components/ui";
import type { AgendaWalkIn } from "@/lib/appointments/agenda-api";
import {
  agendaStates,
  walkInClientLabel,
} from "@/lib/appointments/agenda-display";

import type { AgendaRowProps } from "./agenda-editor";
import { AgendaReceiptSummary } from "./agenda-receipt-summary";
import type { AgendaWalkInAction } from "./agenda-walk-in-change-modal";
import styles from "./agenda-workspace.module.css";

type AgendaWalkInRowProps = Omit<AgendaRowProps, "date"> & {
  walkIn: AgendaWalkIn;
};

export function AgendaWalkInRow({
  walkIn,
  owner,
  canWrite,
  disabled,
  timeZone,
  formatters,
  onEdit,
}: AgendaWalkInRowProps) {
  const time = formatters.time.format(new Date(walkIn.occurred_at));
  const subject = `${walkInClientLabel(walkIn)}, ${time}`;

  function changeButton(
    action: AgendaWalkInAction,
    label: string,
    accessiblePrefix: string,
  ) {
    return (
      <Button
        variant="secondary"
        aria-haspopup="dialog"
        aria-label={`${accessiblePrefix} ${subject}`}
        disabled={disabled}
        onClick={(event) =>
          onEdit(event.currentTarget, {
            kind: "walk-in-change",
            action,
            timeZone,
            origin: walkIn,
          })
        }
      >
        {label}
      </Button>
    );
  }

  return (
    <RecordSummary
      title={walkInClientLabel(walkIn)}
      actions={
        <div className={styles.rowActions}>
          <Button
            variant="secondary"
            aria-haspopup="dialog"
            aria-label={`Histórico de ${subject}`}
            disabled={disabled}
            onClick={(event) =>
              onEdit(event.currentTarget, {
                kind: "history",
                record: { kind: "walk-in", item: walkIn },
              })
            }
          >
            Histórico
          </Button>
          {owner && canWrite && !walkIn.completion.voided_at ? (
            <>
              {changeButton(
                "correction",
                "Corrigir valor",
                "Corrigir valor de",
              )}
              {changeButton("void", "Anular", "Anular atendimento de")}
            </>
          ) : null}
        </div>
      }
      status={{
        label: agendaStates.completed,
        tone: walkIn.completion.voided_at ? "neutral" : "success",
      }}
    >
      <span>Sem agendamento</span>
      <span>{walkIn.service_name}</span>
      {owner ? <span>{walkIn.professional_name}</span> : null}
      <span className={styles.interval}>
        <time dateTime={walkIn.occurred_at}>{time}</time>
      </span>
      <AgendaReceiptSummary
        completion={walkIn.completion}
        priceCents={walkIn.price_cents}
        priceLabel="Preço do serviço"
      />
    </RecordSummary>
  );
}
