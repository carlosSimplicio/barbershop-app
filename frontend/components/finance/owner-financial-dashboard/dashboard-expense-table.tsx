import type { Ref } from "react";

import { DataTable, PageNavigation } from "@/components/ui";
import { FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import { formatOfferingPrice } from "@/lib/catalog/money";
import type { FinancialDashboard } from "@/lib/finance/financial-dashboard";
import { civilDateLabel } from "@/lib/finance/period";

type DashboardExpenseTableProps = {
  page: NonNullable<FinancialDashboard["expenses"]>;
  busy: boolean;
  navigationRef: Ref<HTMLElement>;
  onPageChange: (offset: number) => void;
};

export function DashboardExpenseTable({
  page,
  busy,
  navigationRef,
  onPageChange,
}: DashboardExpenseTableProps) {
  return (
    <>
      {page.items.length === 0 ? (
        <p role="status">
          {page.offset === FIRST_PAGE_OFFSET
            ? "Nenhuma despesa paga neste período."
            : "Nenhuma despesa paga nesta página."}
        </p>
      ) : (
        <DataTable
          caption="Despesas pagas do período"
          rows={page.items}
          columns={[
            { title: "Descrição", render: (item) => item.description },
            { title: "Categoria", render: (item) => item.category_name },
            {
              title: "Data de pagamento",
              render: (item) => (
                <time dateTime={item.paid_date}>
                  {civilDateLabel(item.paid_date)}
                </time>
              ),
            },
            {
              title: "Valor",
              numeric: true,
              render: (item) => formatOfferingPrice(item.amount_cents),
            },
          ]}
        />
      )}
      <PageNavigation
        label="Paginação das despesas"
        page={page}
        busy={busy}
        ref={navigationRef}
        onPageChange={onPageChange}
      />
    </>
  );
}
