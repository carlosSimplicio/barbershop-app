import type { Metadata } from "next";

import { OwnerPanelShell } from "@/components/session/owner-panel-shell/owner-panel-shell";
import { SessionGuard } from "@/components/session/session-guard/session-guard";
import { SubscriptionWorkspace } from "@/components/subscriptions/subscription-workspace";

export const metadata: Metadata = {
  title: "Assinatura | Barbershop",
  description: "Situação da assinatura do estabelecimento.",
};

export default function SubscriptionPage() {
  return (
    <SessionGuard require="owner">
      <OwnerPanelShell activePage="subscription">
        <SubscriptionWorkspace />
      </OwnerPanelShell>
    </SessionGuard>
  );
}
