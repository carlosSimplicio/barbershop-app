"use client";

import { useRouter } from "next/navigation";
import { useId, useRef, useState, useTransition } from "react";

import { Button, Feedback, SelectField, TextField } from "@/components/ui";
import { formatOfferingPrice } from "@/lib/catalog/money";
import type {
  BookingConfirmation,
  BookingTerms,
} from "@/lib/establishment/public-booking-api";
import {
  bookingTimeFormatter,
  isBookingDate,
  type BookingCatalog,
  type BookingSlot,
} from "@/lib/establishment/public-booking";

import styles from "./public-booking.module.css";
import {
  BookingCustomerForm,
  type BookingAttempt,
  type BookingDraft,
} from "./booking-customer-form";
import { useBookingAvailability } from "./use-booking-availability";

type PublicBookingProps = { slug: string; catalog: BookingCatalog };

type BookingSelection = {
  serviceId: string;
  professionalId: string;
  date: string;
  startsAt: string;
  revision: number;
};

export function PublicBooking(props: PublicBookingProps) {
  return <BookingFlow key={props.slug} {...props} />;
}

function BookingFlow({ slug, catalog }: PublicBookingProps) {
  const title = useId();
  const router = useRouter();
  const [refreshing, startRefresh] = useTransition();
  const [draft, setDraft] = useState<BookingDraft>({ name: "", phone: "" });
  const attemptRef = useRef<BookingAttempt | undefined>(undefined);
  const refresh = () => startRefresh(() => router.refresh());

  return (
    <section className={styles.booking} aria-labelledby={title}>
      <h2 id={title}>Agendar horário</h2>
      {catalog.state === "ready" ? (
        catalog.options.services.length ? (
          <BookingSelector
            key={`${slug}:${catalog.options.time_zone}`}
            slug={slug}
            catalog={catalog}
            refresh={refresh}
            refreshing={refreshing}
            draft={draft}
            onDraftChange={setDraft}
            attemptRef={attemptRef}
          />
        ) : (
          <p className={styles.message} role="status">
            Nenhum serviço está disponível para agendamento.
          </p>
        )
      ) : catalog.state === "unavailable" ? (
        <ScheduleUnavailable />
      ) : (
        <Feedback
          variant="error"
          title="Não foi possível carregar as opções"
          action={
            <Button variant="secondary" disabled={refreshing} onClick={refresh}>
              {refreshing ? "Atualizando…" : "Tentar novamente"}
            </Button>
          }
        >
          Tente consultar novamente os serviços disponíveis.
        </Feedback>
      )}
    </section>
  );
}

function BookingSelector({
  slug,
  catalog,
  refresh,
  refreshing,
  draft,
  onDraftChange,
  attemptRef,
}: {
  slug: string;
  catalog: Extract<BookingCatalog, { state: "ready" }>;
  refresh: () => void;
  refreshing: boolean;
  draft: BookingDraft;
  onDraftChange: (draft: BookingDraft) => void;
  attemptRef: React.RefObject<BookingAttempt | undefined>;
}) {
  const [selection, setSelection] = useState<BookingSelection>({
    serviceId: "",
    professionalId: "",
    date: catalog.today,
    startsAt: "",
    revision: 0,
  });
  const [submitting, setSubmitting] = useState(false);
  const [termsUpdates, setTermsUpdates] = useState<{
    catalog: typeof catalog;
    byService: Record<string, BookingTerms>;
  }>();
  const [confirmation, setConfirmation] = useState<{
    booking: BookingConfirmation;
    service: string;
    professional: string;
  }>();
  const { services, time_zone: timeZone } = catalog.options;
  const service = services.find(({ id }) => id === selection.serviceId);
  const professional = service?.professionals.find(
    ({ id }) => id === selection.professionalId,
  );
  const currentTerms =
    termsUpdates?.catalog === catalog ? termsUpdates.byService : undefined;
  const terms = service ? (currentTerms?.[service.id] ?? service) : undefined;
  const invalidDate =
    selection.date !== "" &&
    (!isBookingDate(selection.date) || selection.date < catalog.today);
  const availability = useBookingAvailability(
    slug,
    {
      serviceId: confirmation ? "" : (service?.id ?? ""),
      professionalId: professional?.id ?? "",
      date: invalidDate ? "" : selection.date,
      timeZone,
    },
    selection.revision,
  );
  const slot =
    availability.state === "ready"
      ? availability.slots.find(
          ({ starts_at }) => starts_at === selection.startsAt,
        )
      : undefined;

  function changeSelection(
    change: Partial<
      Pick<BookingSelection, "serviceId" | "professionalId" | "date">
    >,
  ) {
    setSelection((current) => ({
      ...current,
      ...change,
      startsAt: "",
      revision: current.revision + 1,
    }));
  }

  if (confirmation) {
    const { booking } = confirmation;
    const starts = new Date(booking.starts_at);
    const date = new Intl.DateTimeFormat("pt-BR", {
      dateStyle: "long",
      timeZone: booking.time_zone,
    });
    return (
      <Feedback
        title="Agendamento confirmado"
        variant="success"
        action={
          <Button
            variant="secondary"
            onClick={() => setConfirmation(undefined)}
          >
            Agendar outro horário
          </Button>
        }
      >
        <p>
          {confirmation.service} com {confirmation.professional}
        </p>
        <p>
          {date.format(starts)} às{" "}
          {bookingTimeFormatter(booking.time_zone).format(starts)}
        </p>
        <p>
          {formatOfferingPrice(booking.price_cents)} ·{" "}
          {booking.duration_minutes} min
        </p>
      </Feedback>
    );
  }

  return (
    <div className={styles.selector}>
      <SelectField
        label="Serviço"
        disabled={submitting}
        value={service?.id ?? ""}
        onChange={(event) =>
          changeSelection({ serviceId: event.target.value, professionalId: "" })
        }
      >
        <option value="">Selecione um serviço</option>
        {services.map((option) => (
          <option key={option.id} value={option.id}>
            {option.name}
          </option>
        ))}
      </SelectField>
      {terms ? (
        <p className={styles.terms}>
          {formatOfferingPrice(terms.price_cents)} · {terms.duration_minutes}{" "}
          min
        </p>
      ) : null}
      <SelectField
        label="Profissional"
        value={professional?.id ?? ""}
        disabled={!service || submitting}
        onChange={(event) =>
          changeSelection({ professionalId: event.target.value })
        }
      >
        <option value="">Selecione um profissional</option>
        {service?.professionals.map((option) => (
          <option key={option.id} value={option.id}>
            {option.name}
          </option>
        ))}
      </SelectField>
      <TextField
        label="Data"
        type="date"
        min={catalog.today}
        max="9999-12-31"
        error={
          invalidDate ? "Informe uma data válida a partir de hoje." : undefined
        }
        value={selection.date}
        disabled={!professional || submitting}
        onChange={(event) => changeSelection({ date: event.target.value })}
      />
      {availability.state === "loading" ? (
        <p className={styles.message} role="status">
          Consultando horários…
        </p>
      ) : null}
      {availability.state === "unavailable" ? <ScheduleUnavailable /> : null}
      {availability.state === "changed" ? (
        <Feedback
          variant="warning"
          title="As opções de agendamento mudaram"
          action={
            <Button
              variant="secondary"
              disabled={refreshing}
              onClick={() => {
                changeSelection({ serviceId: "", professionalId: "" });
                refresh();
              }}
            >
              Atualizar opções
            </Button>
          }
        >
          Consulte o catálogo atualizado para escolher um horário.
        </Feedback>
      ) : null}
      {availability.state === "error" ? (
        <Feedback
          variant="error"
          title="Não foi possível consultar os horários"
          action={
            <Button variant="secondary" onClick={() => changeSelection({})}>
              Tentar novamente
            </Button>
          }
        >
          Sua seleção foi preservada.
        </Feedback>
      ) : null}
      {availability.state === "ready" ? (
        availability.slots.length ? (
          <Slots
            slots={availability.slots}
            timeZone={timeZone}
            selected={selection.startsAt}
            disabled={submitting}
            onSelect={(startsAt) =>
              setSelection((current) => ({ ...current, startsAt }))
            }
          />
        ) : (
          <p className={styles.message} role="status">
            Nenhum horário disponível nesta data.
          </p>
        )
      ) : null}
      <BookingCustomerForm
        slug={slug}
        selectionScope={JSON.stringify([
          service?.id,
          professional?.id,
          selection.date,
        ])}
        draft={draft}
        onDraftChange={onDraftChange}
        attemptRef={attemptRef}
        selection={
          service && professional && slot && terms
            ? {
                service_id: service.id,
                professional_id: professional.id,
                starts_at: slot.starts_at,
                time_zone: timeZone,
                expected_price_cents: terms.price_cents,
                expected_duration_minutes: terms.duration_minutes,
              }
            : undefined
        }
        onBusyChange={setSubmitting}
        onTerms={(current) => {
          if (service)
            setTermsUpdates((updates) => ({
              catalog,
              byService: {
                ...(updates?.catalog === catalog ? updates.byService : {}),
                [service.id]: current,
              },
            }));
        }}
        onSlotConflict={() => changeSelection({})}
        onConfirmed={(booking) => {
          if (service && professional) {
            changeSelection({});
            setConfirmation({
              booking,
              service: service.name,
              professional: professional.name,
            });
          }
        }}
      />
    </div>
  );
}

function ScheduleUnavailable() {
  return (
    <Feedback variant="warning" title="Agenda indisponível">
      Este estabelecimento está com os agendamentos indisponíveis no momento.
    </Feedback>
  );
}

function Slots({
  slots,
  timeZone,
  selected,
  disabled,
  onSelect,
}: {
  slots: BookingSlot[];
  timeZone: string;
  selected: string;
  disabled: boolean;
  onSelect: (startsAt: string) => void;
}) {
  const format = bookingTimeFormatter(timeZone);
  return (
    <fieldset className={styles.hours}>
      <legend>Horários disponíveis</legend>
      <div className={styles.slots}>
        {slots.map(({ starts_at: startsAt }) => (
          <Button
            key={startsAt}
            variant={selected === startsAt ? "primary" : "secondary"}
            aria-pressed={selected === startsAt}
            disabled={disabled}
            onClick={() => onSelect(startsAt)}
          >
            {format.format(new Date(startsAt))}
          </Button>
        ))}
      </div>
    </fieldset>
  );
}
