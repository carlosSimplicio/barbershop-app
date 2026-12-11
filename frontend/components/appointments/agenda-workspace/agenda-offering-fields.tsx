import { Button, Feedback, SelectField } from "@/components/ui";
import type { AgendaTarget } from "@/lib/appointments/agenda-api";
import type { BookingOptions } from "@/lib/establishment/public-booking";

export type AgendaOffering = Pick<AgendaTarget, "serviceId" | "professionalId">;

type AgendaOfferingFieldsProps = {
  options: BookingOptions | null | undefined;
  target: AgendaOffering;
  /** Fixes the professional, who then is not asked for. */
  professionalId?: string;
  disabled: boolean;
  emptyMessage: string;
  onChange: (offering: AgendaOffering) => void;
  onReload: () => void;
};

export function AgendaOfferingFields({
  options,
  target,
  professionalId,
  disabled,
  emptyMessage,
  onChange,
  onReload,
}: AgendaOfferingFieldsProps) {
  const option = options?.services.find(({ id }) => id === target.serviceId);

  return (
    <>
      {options === undefined ? <p role="status">Carregando opções…</p> : null}
      {options === null ? (
        <Feedback
          variant="error"
          title="Não foi possível carregar as opções"
          action={
            <Button variant="secondary" onClick={onReload}>
              Tentar novamente
            </Button>
          }
        >
          Verifique sua conexão e tente novamente.
        </Feedback>
      ) : null}
      {options?.services.length === 0 ? (
        <p role="status">{emptyMessage}</p>
      ) : null}
      <SelectField
        label="Serviço"
        value={target.serviceId}
        disabled={disabled || !options?.services.length}
        onChange={(event) => {
          const serviceId = event.currentTarget.value;
          const service = options?.services.find(({ id }) => id === serviceId);
          onChange({
            serviceId,
            professionalId:
              professionalId ??
              (service?.professionals.some(
                ({ id }) => id === target.professionalId,
              )
                ? target.professionalId
                : ""),
          });
        }}
      >
        <option value="">Selecione um serviço</option>
        {options?.services.map((service) => (
          <option key={service.id} value={service.id}>
            {service.name}
          </option>
        ))}
      </SelectField>
      {!professionalId ? (
        <SelectField
          label="Profissional"
          value={target.professionalId}
          disabled={disabled || !option}
          onChange={(event) =>
            onChange({
              serviceId: target.serviceId,
              professionalId: event.currentTarget.value,
            })
          }
        >
          <option value="">Selecione um profissional</option>
          {option?.professionals.map((item) => (
            <option key={item.id} value={item.id}>
              {item.name}
            </option>
          ))}
        </SelectField>
      ) : null}
    </>
  );
}
