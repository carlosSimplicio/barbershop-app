import type { Metadata } from "next";

import { ProfessionalServiceRecords } from "@/components/finance/professional-service-records/professional-service-records";
import { SessionGuard } from "@/components/session/session-guard/session-guard";
import { ActionLink } from "@/components/ui";

import styles from "./page.module.css";

export const metadata: Metadata = {
  title: "Meus atendimentos | Barbershop",
  description: "Consulte seus atendimentos concluídos e comissões.",
};

export default function MyServiceRecordsPage() {
  return (
    <SessionGuard require="professional">
      <main className={styles.page}>
        <header className={styles.header}>
          <h1>Meus atendimentos</h1>
          <ActionLink
            href="/testes"
            variant="secondary"
            aria-label="Voltar à área de testes"
          >
            Voltar
          </ActionLink>
        </header>
        <p className={styles.intro}>
          Valores e comissões dos atendimentos concluídos no período, pela data
          de conclusão. Registros anulados aparecem na lista, mas não entram nos
          totais. Esta consulta não representa pagamento de comissões.
        </p>
        <ProfessionalServiceRecords />
      </main>
    </SessionGuard>
  );
}
