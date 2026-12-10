import { Button, Feedback } from "@/components/ui";
import type { ImpactState } from "@/lib/appointments/use-deactivation-impact";

export function DeactivationImpactPreview({
  state,
  onRetry,
}: {
  state: ImpactState;
  onRetry: () => void;
}) {
  if (state.status !== "error") {
    let message = "Consultando agendamentos futuros…";
    if (state.status === "success") {
      message =
        state.count === 1
          ? "1 agendamento futuro será afetado."
          : `${state.count.toLocaleString("pt-BR")} agendamentos futuros serão afetados.`;
    }
    return <p role="status">{message}</p>;
  }
  return (
    <Feedback
      variant="error"
      title="Não foi possível consultar o impacto"
      action={
        <Button variant="secondary" onClick={onRetry}>
          Tentar novamente
        </Button>
      }
    >
      Aguarde a contagem para confirmar a desativação.
    </Feedback>
  );
}
