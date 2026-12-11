import type { Ref } from "react";

import { Button, RecordSummary } from "@/components/ui";
import type { AgendaAppointment } from "@/lib/appointments/agenda-api";
import { agendaStates } from "@/lib/appointments/agenda-display";

import type { AgendaRowProps } from "./agenda-editor";
import { AgendaReceiptSummary } from "./agenda-receipt-summary";
import type { AgendaStateAction } from "./agenda-state-modal";
import styles from "./agenda-workspace.module.css";

type AgendaAppointmentRowProps = AgendaRowProps & {
  appointment: AgendaAppointment;
  started: boolean;
  historyRef?: Ref<HTMLButtonElement>;
};

export function AgendaAppointmentRow({
  appointment: item,
  started,
  historyRef,
  owner,
  canWrite,
  disabled,
  date,
  timeZone,
  formatters,
  onEdit,
}: AgendaAppointmentRowProps) {
  const start = new Date(item.starts_at);
  const end = new Date(item.ends_at);
  const { completion } = item;
  const crossesDate =
    formatters.civilDate.format(start) !== formatters.civilDate.format(end);

  function stateButton(
    action: AgendaStateAction,
    label: string,
    accessiblePrefix: string,
  ) {
    return (
      <Button
        variant="secondary"
        aria-haspopup="dialog"
        aria-label={`${accessiblePrefix} ${item.client_name}, ${formatters.time.format(start)}`}
        disabled={disabled}
        onClick={(event) =>
          onEdit(event.currentTarget, {
            kind: "state",
            action,
            timeZone,
            origin: item,
          })
        }
      >
        {label}
      </Button>
    );
  }

  return (
    <RecordSummary
      title={item.client_name}
      actions={
        <div className={styles.rowActions}>
          <Button
            ref={historyRef}
            variant="secondary"
            aria-haspopup="dialog"
            aria-label={`Histórico de ${item.client_name}, ${formatters.time.format(start)}`}
            disabled={disabled}
            onClick={(event) =>
              onEdit(event.currentTarget, {
                kind: "history",
                record: { kind: "appointment", item },
              })
            }
          >
            Histórico
          </Button>
          {item.state === "scheduled" && canWrite ? (
            <>
              <Button
                variant="secondary"
                aria-haspopup="dialog"
                aria-label={`Reagendar ${item.client_name}, ${formatters.time.format(start)}`}
                disabled={disabled}
                onClick={(event) =>
                  onEdit(event.currentTarget, {
                    kind: "booking",
                    date,
                    timeZone,
                    origin: item,
                  })
                }
              >
                Reagendar
              </Button>
              {stateButton(
                "cancellation",
                "Cancelar",
                "Cancelar agendamento de",
              )}
              {started && item.price_cents !== undefined
                ? stateButton(
                    "completion",
                    "Concluir",
                    "Concluir atendimento de",
                  )
                : null}
              {started
                ? stateButton("no-show", "Não compareceu", "Não compareceu:")
                : null}
            </>
          ) : owner && canWrite && item.state !== "scheduled" ? (
            <>
              {completion && !completion.voided_at ? (
                <>
                  {stateButton(
                    "completion-correction",
                    "Corrigir valor",
                    "Corrigir valor de",
                  )}
                  {stateButton(
                    "completion-void",
                    "Anular",
                    "Anular registro de",
                  )}
                </>
              ) : null}
              {item.state !== "completed" || completion
                ? stateButton(
                    "state-correction",
                    "Corrigir estado",
                    "Corrigir estado de",
                  )
                : null}
            </>
          ) : null}
        </div>
      }
      status={{
        label: agendaStates[item.state],
        tone:
          item.state === "completed" && !completion?.voided_at
            ? "success"
            : "neutral",
      }}
    >
      <span>{item.service_name}</span>
      {owner ? <span>{item.professional_name}</span> : null}
      <span className={styles.interval}>
        <time dateTime={item.starts_at}>{formatters.time.format(start)}</time>
        <span>até</span>
        <time dateTime={item.ends_at}>
          {crossesDate ? `${formatters.civilDate.format(end)} às ` : ""}
          {formatters.time.format(end)}
        </time>
      </span>
      {completion ? (
        <AgendaReceiptSummary
          completion={completion}
          priceCents={item.price_cents}
          priceLabel="Preço da reserva"
        />
      ) : null}
    </RecordSummary>
  );
}
