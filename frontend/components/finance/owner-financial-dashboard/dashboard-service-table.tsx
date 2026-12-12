import type { Ref } from "react";

import { DataTable, PageNavigation } from "@/components/ui";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  agendaInstantLabel,
  agendaPaymentMethods,
} from "@/lib/appointments/agenda-display";
import { formatOfferingPrice } from "@/lib/catalog/money";
import type { FinancialDashboard } from "@/lib/finance/financial-dashboard";

type DashboardServiceTableProps = {
  page: FinancialDashboard["service_records"];
  timeZone: string;
  busy: boolean;
  navigationRef: Ref<HTMLElement>;
  onPageChange: (offset: number) => void;
};

export function DashboardServiceTable({
  page,
  timeZone,
  busy,
  navigationRef,
  onPageChange,
}: DashboardServiceTableProps) {
  return (
    <>
      {page.items.length === 0 ? (
        <p role="status">
          {page.offset === FIRST_PAGE_OFFSET
            ? "Nenhum atendimento válido neste período."
            : "Nenhum atendimento válido nesta página."}
        </p>
      ) : (
        <DataTable
          caption="Atendimentos do período"
          rows={page.items}
          columns={[
            {
              title: "Reconhecimento",
              render: (item) => (
                <time dateTime={item.recognized_at}>
                  {agendaInstantLabel(item.recognized_at, timeZone)}
                </time>
              ),
            },
            { title: "Profissional", render: (item) => item.professional_name },
            { title: "Serviço", render: (item) => item.service_name },
            {
              title: "Pagamento",
              render: (item) =>
                item.payment_method
                  ? agendaPaymentMethods[item.payment_method]
                  : "Gratuito",
            },
            {
              title: "Valor",
              numeric: true,
              render: (item) => formatOfferingPrice(item.charged_amount_cents),
            },
            {
              title: "Comissão",
              numeric: true,
              render: (item) =>
                formatOfferingPrice(item.commission_amount_cents),
            },
          ]}
        />
      )}
      <PageNavigation
        label="Paginação dos atendimentos"
        page={page}
        busy={busy}
        ref={navigationRef}
        onPageChange={onPageChange}
      />
    </>
  );
}
