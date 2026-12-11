import type { Metadata } from "next";

import { AgendaEntry } from "@/components/appointments/agenda-workspace/agenda-workspace";
import { SessionGuard } from "@/components/session/session-guard/session-guard";

export const metadata: Metadata = {
  title: "Agenda | Barbershop",
  description: "Consulte os agendamentos do estabelecimento.",
};

export default function AgendaPage() {
  return (
    <SessionGuard require="staff">
      <AgendaEntry />
    </SessionGuard>
  );
}
