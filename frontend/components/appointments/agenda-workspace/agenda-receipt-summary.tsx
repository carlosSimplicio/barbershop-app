import type { AgendaCompletion } from "@/lib/appointments/agenda-api";
import { describeAgendaPayment } from "@/lib/appointments/agenda-display";
import { formatOfferingPrice } from "@/lib/catalog/money";

type AgendaReceiptSummaryProps = {
  completion: AgendaCompletion;
  priceCents: number | undefined;
  priceLabel: string;
};

export function AgendaReceiptSummary({
  completion,
  priceCents,
  priceLabel,
}: AgendaReceiptSummaryProps) {
  return (
    <>
      {completion.voided_at ? (
        <strong>Registro financeiro anulado</strong>
      ) : null}
      <span>
        {completion.voided_at ? "Valor desconsiderado: " : "Valor: "}
        {describeAgendaPayment(completion)}
      </span>
      {priceCents !== undefined &&
      completion.charged_amount_cents !== priceCents ? (
        <span>
          {priceLabel}: {formatOfferingPrice(priceCents)}
        </span>
      ) : null}
      <span>
        {completion.voided_at ? "Comissão desconsiderada: " : "Comissão: "}
        {formatOfferingPrice(completion.commission_amount_cents)}
      </span>
    </>
  );
}
