import type { Metadata } from "next";

import { OwnerFinancialDashboard } from "@/components/finance/owner-financial-dashboard/owner-financial-dashboard";
import { OwnerPanelShell } from "@/components/session/owner-panel-shell/owner-panel-shell";
import { SessionGuard } from "@/components/session/session-guard/session-guard";

export const metadata: Metadata = {
  title: "Financeiro | Barbershop",
  description: "Indicadores financeiros do estabelecimento por período.",
};

export default function FinancialDashboardPage() {
  return (
    <SessionGuard require="owner">
      <OwnerPanelShell activePage="finance">
        <OwnerFinancialDashboard />
      </OwnerPanelShell>
    </SessionGuard>
  );
}
