import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";

import {
  Button,
  Feedback,
  ModalActions,
  SelectField,
  TextField,
} from "@/components/ui";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  confirmRescheduling,
  getReschedulingAvailability,
  getReschedulingOptions,
  type ReschedulingAvailability,
  type ReschedulingConfirmation,
  type ReschedulingFailure,
  type ReschedulingOptions,
  type ReschedulingResult,
} from "@/lib/establishment/public-appointment-rescheduling-api";
import {
  bookingLocalDate,
  bookingTimeFormatter,
  formatBookingWait,
  isBookingDate,
} from "@/lib/establishment/public-booking";

import { BookingSlots } from "../public-booking/booking-slots";
import styles from "./public-appointment-lookup.module.css";

type EditorProps = {
  slug: string;
  phone: string;
  appointmentID: string;
  onClose: () => void;
  onRefresh: () => void;
  onBusyChange: (pending: boolean) => void;
  onConfirmed: (confirmation: ReschedulingConfirmation) => void;
};

type FormProps = EditorProps & { options: ReschedulingOptions };
type Selection = {
  serviceID: string;
  professionalID: string;
  date: string;
  startsAt: string;
};
type AvailabilityRead = {
  key: string;
  result: ReschedulingResult<ReschedulingAvailability>;
};
type Attempt = { fingerprint: string; key: string };

const failureMessages = {
  deadline: [
    "Prazo para reagendamento encerrado",
    "O prazo definido pelo estabelecimento já passou.",
  ],
  schedule_unavailable: [
    "Agenda indisponível",
    "O estabelecimento está com a agenda fechada para alterações.",
  ],
  unavailable: [
    "Agendamento ou opção indisponível",
    "Volte à consulta para conferir as opções atuais.",
  ],
  changed: [
    "Agendamento atualizado",
    "Volte à consulta para conferir os dados atuais da reserva.",
  ],
  slot: ["Horário indisponível", "Escolha outro horário."],
  unchanged: [
    "Nenhuma alteração",
    "Escolha outro serviço, profissional ou horário.",
  ],
  terms: [
    "O preço ou a duração mudou",
    "Confira os novos valores antes de confirmar.",
  ],
  limited: [
    "Limite de tentativas atingido",
    "Aguarde antes de tentar novamente.",
  ],
  error: ["Não foi possível reagendar", "Tente novamente em instantes."],
} satisfies Record<ReschedulingFailure["state"], [string, string]>;

export function PublicReschedulingEditor(props: EditorProps) {
  const { slug, phone, appointmentID, onClose, onRefresh } = props;
  const [options, setOptions] =
    useState<ReschedulingResult<ReschedulingOptions>>();
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    void getReschedulingOptions(
      slug,
      { phone, appointment_id: appointmentID },
      controller.signal,
    ).then((result) => {
      if (!controller.signal.aborted) setOptions(result);
    });
    return () => controller.abort();
  }, [slug, phone, appointmentID, retry]);

  if (options?.state === "ready")
    return <ReschedulingForm {...props} options={options.value} />;
  const canRetry = options?.state === "error" || options?.state === "limited";
  return (
    <>
      {options ? (
        <ReschedulingFeedback failure={options} />
      ) : (
        <p role="status">Carregando opções de reagendamento…</p>
      )}
      <ModalActions>
        <Button variant="secondary" onClick={onClose}>
          Voltar
        </Button>
        {canRetry ? (
          <Button
            onClick={() => {
              setOptions(undefined);
              setRetry((value) => value + 1);
            }}
          >
            Tentar novamente
          </Button>
        ) : null}
        {options && mustReopen(options) ? (
          <Button onClick={onRefresh}>Voltar à consulta</Button>
        ) : null}
      </ModalActions>
    </>
  );
}

function ReschedulingForm({
  slug,
  phone,
  appointmentID,
  onClose,
  onRefresh,
  onBusyChange,
  onConfirmed,
  options: {
    reservation,
    catalog: { services, time_zone: timeZone },
  },
}: FormProps) {
  const [selection, setSelection] = useState<Selection>(() => {
    const initial = services.find(({ id }) => id === reservation.service_id);
    const professional = initial?.professionals.find(
      ({ id }) => id === reservation.professional_id,
    );
    return {
      serviceID: initial?.id ?? "",
      professionalID: professional?.id ?? "",
      date: bookingLocalDate(new Date(reservation.starts_at), timeZone),
      startsAt: "",
    };
  });
  const [read, setRead] = useState<AvailabilityRead>();
  const [failure, setFailure] = useState<ReschedulingFailure>();
  const [retry, setRetry] = useState(0);
  const attempt = useRef<Attempt>(null);
  const { begin, submitting, isPending } = useMutationRequest(onBusyChange);
  const { serviceID, professionalID, date, startsAt } = selection;
  const service = services.find(({ id }) => id === serviceID);
  const professional = service?.professionals.find(
    ({ id }) => id === professionalID,
  );
  const hasDate = isBookingDate(date);
  const canLoad = Boolean(professional && hasDate);
  const queryKey = JSON.stringify([serviceID, professionalID, date, retry]);
  const day = read?.key === queryKey ? read.result : undefined;
  const available = day?.state === "ready" ? day.value : undefined;
  const slot = available?.slots.find(({ starts_at }) => starts_at === startsAt);
  const changed =
    serviceID !== reservation.service_id ||
    professionalID !== reservation.professional_id ||
    Date.parse(startsAt) !== Date.parse(reservation.starts_at);
  const visibleFailure = (day?.state !== "ready" ? day : undefined) ?? failure;
  const finalRefusal =
    visibleFailure?.state === "deadline" ||
    visibleFailure?.state === "schedule_unavailable" ||
    (visibleFailure !== undefined && mustReopen(visibleFailure));

  useEffect(() => {
    if (!canLoad) return;
    const controller = new AbortController();
    void getReschedulingAvailability(
      slug,
      {
        phone,
        appointment_id: appointmentID,
        version: reservation.version,
        service_id: serviceID,
        professional_id: professionalID,
        date,
      },
      timeZone,
      controller.signal,
    ).then((result) => {
      if (!controller.signal.aborted) setRead({ key: queryKey, result });
    });
    return () => controller.abort();
  }, [
    slug,
    phone,
    appointmentID,
    reservation.version,
    serviceID,
    professionalID,
    date,
    timeZone,
    canLoad,
    queryKey,
  ]);

  function change(patch: Partial<Selection>) {
    if (isPending()) return;
    setSelection((previous) => ({ ...previous, startsAt: "", ...patch }));
    if (patch.startsAt === undefined) setRetry((value) => value + 1);
    setFailure(undefined);
  }

  function retryHours(keepStart: boolean) {
    if (!keepStart) setSelection((previous) => ({ ...previous, startsAt: "" }));
    setRetry((value) => value + 1);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!available || !slot || !changed || finalRefusal) return;
    const request = begin();
    if (!request) return;
    const payload = {
      phone,
      appointment_id: appointmentID,
      version: reservation.version,
      service_id: serviceID,
      professional_id: professionalID,
      starts_at: slot.starts_at,
      time_zone: timeZone,
      expected_price_cents: available.terms.price_cents,
      expected_duration_minutes: available.terms.duration_minutes,
    };
    try {
      const fingerprint = JSON.stringify(payload);
      if (attempt.current?.fingerprint !== fingerprint) {
        attempt.current = { fingerprint, key: crypto.randomUUID() };
      }
      const result = await confirmRescheduling(
        slug,
        { ...payload, operation_key: attempt.current.key },
        request.signal,
      );
      if (request.signal.aborted) return;
      if (result.state === "ready") {
        onConfirmed(result.value);
        return;
      }
      setFailure(result);
      if (result.state === "terms") retryHours(result.slotAvailable);
      if (result.state === "slot") retryHours(false);
    } catch {
      if (!request.signal.aborted) setFailure({ state: "error" });
    } finally {
      request.finish();
    }
  }

  return (
    <form
      className={styles.rescheduleForm}
      onSubmit={(event) => void submit(event)}
      aria-label="Escolher novo agendamento"
    >
      <p>
        <strong>Reserva atual</strong>
        <br />
        {reservation.service_name} com {reservation.professional_name}
        <br />
        {formatRescheduledStart(reservation.starts_at, timeZone)}
      </p>
      {services.length ? (
        <>
          <SelectField
            label="Serviço"
            value={serviceID}
            disabled={submitting || finalRefusal}
            onChange={(event) =>
              change({ serviceID: event.target.value, professionalID: "" })
            }
          >
            <option value="">Selecione um serviço</option>
            {services.map(({ id, name }) => (
              <option key={id} value={id}>
                {name}
              </option>
            ))}
          </SelectField>
          <SelectField
            label="Profissional"
            value={professionalID}
            disabled={!service || submitting || finalRefusal}
            onChange={(event) => change({ professionalID: event.target.value })}
          >
            <option value="">Selecione um profissional</option>
            {service?.professionals.map(({ id, name }) => (
              <option key={id} value={id}>
                {name}
              </option>
            ))}
          </SelectField>
          <TextField
            label="Data"
            type="date"
            value={date}
            disabled={submitting || finalRefusal}
            error={date && !hasDate ? "Informe uma data válida." : undefined}
            onChange={(event) => change({ date: event.target.value })}
          />
          {canLoad && !day ? <p role="status">Consultando horários…</p> : null}
          {available ? (
            available.slots.length ? (
              <BookingSlots
                slots={available.slots}
                timeZone={timeZone}
                selected={startsAt}
                disabled={submitting || finalRefusal}
                onSelect={(value) => change({ startsAt: value })}
              />
            ) : (
              <p role="status">Nenhum horário disponível nesta data.</p>
            )
          ) : null}
          {available && slot && service && professional ? (
            <div aria-live="polite">
              <strong>Novo agendamento</strong>
              <div>
                {service.name} com {professional.name}
              </div>
              <div>{formatRescheduledStart(slot.starts_at, timeZone)}</div>
              <div>
                {formatOfferingPrice(available.terms.price_cents)} ·{" "}
                {available.terms.duration_minutes} min
              </div>
            </div>
          ) : null}
        </>
      ) : (
        <Feedback variant="warning" title="Nenhuma opção disponível">
          A agenda não tem serviços e profissionais disponíveis para esta troca.
        </Feedback>
      )}
      {visibleFailure ? (
        <ReschedulingFeedback failure={visibleFailure} />
      ) : null}
      <ModalActions>
        <Button variant="secondary" disabled={submitting} onClick={onClose}>
          Voltar
        </Button>
        {day && (day.state === "limited" || day.state === "error") ? (
          <Button
            variant="secondary"
            onClick={() => {
              setFailure(undefined);
              retryHours(false);
            }}
          >
            Consultar horários
          </Button>
        ) : null}
        {visibleFailure && mustReopen(visibleFailure) ? (
          <Button onClick={onRefresh}>Voltar à consulta</Button>
        ) : null}
        {services.length && (!visibleFailure || !mustReopen(visibleFailure)) ? (
          <Button
            type="submit"
            disabled={!slot || !changed || submitting || finalRefusal}
          >
            {submitting ? "Confirmando…" : "Confirmar"}
          </Button>
        ) : null}
      </ModalActions>
    </form>
  );
}

function mustReopen(failure: ReschedulingFailure) {
  return failure.state === "changed" || failure.state === "unavailable";
}

function ReschedulingFeedback({ failure }: { failure: ReschedulingFailure }) {
  const [title, message] = failureMessages[failure.state];
  return (
    <Feedback
      variant={failure.state === "error" ? "error" : "warning"}
      title={title}
    >
      {failure.state === "limited" && failure.retryAfterSeconds !== undefined
        ? `Aguarde ${formatBookingWait(failure.retryAfterSeconds)} antes de tentar novamente.`
        : message}
    </Feedback>
  );
}

export function formatRescheduledStart(value: string, timeZone: string) {
  const start = new Date(value);
  const date = new Intl.DateTimeFormat("pt-BR", {
    dateStyle: "long",
    timeZone,
  });
  return `${date.format(start)} às ${bookingTimeFormatter(timeZone).format(start)}`;
}
