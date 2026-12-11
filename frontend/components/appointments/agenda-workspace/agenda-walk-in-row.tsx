import { RecordSummary } from "@/components/ui";
import type { AgendaWalkIn } from "@/lib/appointments/agenda-api";
import {
  agendaStates,
  walkInClientLabel,
} from "@/lib/appointments/agenda-display";

import type { AgendaRowProps } from "./agenda-editor";
import { AgendaReceiptSummary } from "./agenda-receipt-summary";

type AgendaWalkInRowProps = Pick<AgendaRowProps, "owner" | "formatters"> & {
  walkIn: AgendaWalkIn;
};

export function AgendaWalkInRow({
  walkIn,
  owner,
  formatters,
}: AgendaWalkInRowProps) {
  return (
    <RecordSummary
      title={walkInClientLabel(walkIn)}
      status={{
        label: agendaStates.completed,
        tone: walkIn.completion.voided_at ? "neutral" : "success",
      }}
    >
      <span>Sem agendamento</span>
      <span>{walkIn.service_name}</span>
      {owner ? <span>{walkIn.professional_name}</span> : null}
      <time dateTime={walkIn.occurred_at}>
        {formatters.time.format(new Date(walkIn.occurred_at))}
      </time>
      <AgendaReceiptSummary
        completion={walkIn.completion}
        priceCents={walkIn.price_cents}
        priceLabel="Preço do serviço"
      />
    </RecordSummary>
  );
}
