import type { Metadata } from "next";

import { ExpensesWorkspace } from "@/components/finance/expenses-workspace/expenses-workspace";
import { OwnerPanelShell } from "@/components/session/owner-panel-shell/owner-panel-shell";
import { SessionGuard } from "@/components/session/session-guard/session-guard";

export const metadata: Metadata = {
  title: "Despesas | Barbershop",
  description: "Despesas previstas, pagas e canceladas do estabelecimento.",
};

export default function ExpensesPage() {
  return (
    <SessionGuard require="owner">
      <OwnerPanelShell activePage="expenses">
        <ExpensesWorkspace />
      </OwnerPanelShell>
    </SessionGuard>
  );
}
