"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";
import type { FormEvent, RefObject } from "react";

import { BookingSlots } from "@/components/establishment/public-booking/booking-slots";
import {
  BrazilianPhoneField,
  Button,
  Feedback,
  Modal,
  ModalActions,
  SelectField,
  TextField,
} from "@/components/ui";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import {
  createAgendaBooking,
  getAgendaAvailability,
  listAgendaOptions,
  rescheduleAgendaBooking,
  type AgendaAppointment,
  type AgendaAvailability,
  type AgendaBooking,
  type AgendaTarget,
} from "@/lib/appointments/agenda-api";
import {
  agendaTimeFormatters,
  isAgendaAppointment,
  isAgendaTimeZone,
} from "@/lib/appointments/agenda-display";
import { formatOfferingPrice } from "@/lib/catalog/money";
import { isBookingTerms } from "@/lib/establishment/public-booking-api";
import {
  isBookingDate,
  isBookingOptions,
  isBookingPhoneComplete,
  isBookingSlot,
  isRecord,
  type BookingOptions,
} from "@/lib/establishment/public-booking";

import styles from "./agenda-workspace.module.css";

type BookingModalProps = {
  date: string;
  initialTimeZone: string;
  origin?: AgendaAppointment;
  professionalId?: string;
  canWrite: boolean;
  triggerRef: RefObject<HTMLButtonElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onClose: () => void;
  onConfirmed: (booking: AgendaBooking) => void;
  onReadOnly: () => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
  onRefreshAgenda: () => void;
};

type AvailabilityRead = { target: AgendaTarget; page?: AgendaAvailability };
type BookingFailure = { message: string; warning?: boolean };
type ConfirmedBooking = AgendaBooking & { scheduleChanged: boolean };

export function AgendaBookingModal({
  date,
  initialTimeZone,
  origin,
  professionalId,
  canWrite,
  triggerRef,
  fallbackFocusRef,
  onClose,
  onConfirmed,
  onReadOnly,
  onSessionRefused,
  onRefreshAgenda,
}: BookingModalProps) {
  const [target, setTarget] = useState<AgendaTarget>({
    serviceId: origin?.service_id ?? "",
    professionalId: professionalId ?? origin?.professional_id ?? "",
    date,
  });
  const [options, setOptions] = useState<BookingOptions | null>();
  const [optionsReload, setOptionsReload] = useState(0);
  const [slotRead, setSlotRead] = useState<AvailabilityRead>();
  const [startsAt, setStartsAt] = useState("");
  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [failure, setFailure] = useState<BookingFailure>();
  const [stale, setStale] = useState(false);
  const [confirmed, setConfirmed] = useState<ConfirmedBooking>();
  const attempt = useRef<{ input: string; key: string } | undefined>(undefined);
  const { begin, submitting, isPending } = useMutationRequest();
  const sessionRefused = useEffectEvent(onSessionRefused);
  const optionsChanged = useEffectEvent(reloadChangedOptions);
  const disabled = submitting || !canWrite || stale;
  const option = options?.services.find(
    (service) => service.id === target.serviceId,
  );
  const validTarget = Boolean(
    options &&
    option?.professionals.some(
      (professional) => professional.id === target.professionalId,
    ) &&
    isBookingDate(target.date),
  );
  const currentSlots = slotRead?.target === target ? slotRead : undefined;
  const availability = currentSlots?.page;
  const selectedSlot = availability?.slots.find(
    (slot) => slot.starts_at === startsAt,
  );
  const validClient =
    !!origin ||
    (name.trim() !== "" &&
      !name.includes("\0") &&
      isBookingPhoneComplete(phone));
  const genericFailure = origin
    ? "Não foi possível reagendar."
    : "Não foi possível confirmar o agendamento.";

  useEffect(() => {
    const controller = new AbortController();
    void listAgendaOptions(controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        if (
          response.status === 401 ||
          (response.state === "error" &&
            response.error.code === "password_change_required")
        ) {
          sessionRefused(response.status !== 401);
          return;
        }
        setOptions(
          response.state === "success" &&
            response.status === 200 &&
            isBookingOptions(response.data) &&
            isAgendaTimeZone(response.data.time_zone)
            ? response.data
            : null,
        );
      })
      .catch(() => {
        if (!controller.signal.aborted) setOptions(null);
      });
    return () => controller.abort();
  }, [optionsReload]);

  useEffect(() => {
    if (!validTarget || !canWrite || !options || confirmed || stale) return;
    const controller = new AbortController();
    void getAgendaAvailability(target, controller.signal, origin)
      .then((response) => {
        if (controller.signal.aborted) return;
        if (
          response.status === 401 ||
          (response.state === "error" &&
            response.error.code === "password_change_required")
        ) {
          sessionRefused(response.status !== 401);
          return;
        }
        const page =
          response.state === "success" && response.status === 200
            ? response.data
            : undefined;
        if (
          origin &&
          response.state === "error" &&
          staleReservationCode(response.error.code)
        ) {
          setStale(true);
          return;
        }
        if (
          response.status === 404 ||
          (isAgendaTimeZone(page?.time_zone) &&
            page?.time_zone !== options.time_zone)
        ) {
          optionsChanged();
          return;
        }
        setSlotRead({
          target,
          page:
            page &&
            page.date === target.date &&
            page.time_zone === options.time_zone &&
            isBookingTerms(page.terms) &&
            Array.isArray(page.slots) &&
            page.slots.every(isBookingSlot)
              ? page
              : undefined,
        });
      })
      .catch(() => {
        if (!controller.signal.aborted) setSlotRead({ target });
      });
    return () => controller.abort();
  }, [target, options, validTarget, canWrite, confirmed, origin, stale]);

  function updateTarget(next: AgendaTarget) {
    setStartsAt("");
    setFailure(undefined);
    setTarget(next);
  }

  function reloadChangedOptions() {
    updateTarget({
      date: target.date,
      professionalId: professionalId ?? "",
      serviceId: "",
    });
    setOptions(undefined);
    setOptionsReload((value) => value + 1);
    setFailure({
      message: "As opções mudaram. Escolha o serviço e o horário novamente.",
      warning: true,
    });
  }

  function close() {
    if (!isPending()) onClose();
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (disabled || !availability || !selectedSlot || !validClient || confirmed)
      return;
    const request = begin();
    if (!request) return;
    try {
      setFailure(undefined);
      const input = {
        service_id: target.serviceId,
        professional_id: target.professionalId,
        starts_at: selectedSlot.starts_at,
        time_zone: availability.time_zone,
        expected_price_cents: availability.terms.price_cents,
        expected_duration_minutes: availability.terms.duration_minutes,
      };
      const requestFields = origin
        ? { version: origin.version }
        : { name: name.trim(), phone };
      const fingerprint = JSON.stringify({ ...input, ...requestFields });
      if (attempt.current?.input !== fingerprint)
        attempt.current = { input: fingerprint, key: crypto.randomUUID() };
      const payload = { ...input, operation_key: attempt.current.key };
      const result = origin
        ? await rescheduleAgendaBooking(
            origin.id,
            { ...payload, version: origin.version },
            request.signal,
          )
        : await createAgendaBooking(
            { ...payload, name: name.trim(), phone },
            request.signal,
          );
      if (request.signal.aborted) return;
      if (
        result.status === 401 ||
        (result.state === "error" &&
          result.error.code === "password_change_required")
      ) {
        onSessionRefused(result.status !== 401);
        return;
      }
      if (
        result.state === "success" &&
        result.status === (origin ? 200 : 201) &&
        result.data?.time_zone === input.time_zone &&
        isAgendaAppointment(result.data.appointment) &&
        (!origin || result.data.appointment.id === origin.id) &&
        (!professionalId ||
          result.data.appointment.professional_id === professionalId) &&
        isBookingTerms(result.data.terms)
      ) {
        setName("");
        setPhone("");
        attempt.current = undefined;
        setConfirmed({
          ...result.data,
          scheduleChanged:
            Date.parse(result.data.appointment.starts_at) !==
            Date.parse(input.starts_at),
        });
        onConfirmed(result.data);
        return;
      }
      if (result.state === "error") {
        const error: unknown = result.error;
        if (origin && staleReservationCode(result.error.code)) {
          setStale(true);
          return;
        }
        if (origin && result.error.code === "appointment_unchanged") {
          setFailure({
            message:
              "Altere o serviço, o profissional ou o horário para reagendar.",
            warning: true,
          });
          return;
        }
        if (result.error.code === "read_only") {
          onReadOnly();
          setFailure({
            message: "O estabelecimento está em modo somente leitura.",
            warning: true,
          });
          return;
        }
        if (
          result.status === 409 &&
          result.error.code === "terms_changed" &&
          isRecord(error) &&
          isBookingTerms(error.current_terms) &&
          typeof error.slot_available === "boolean"
        ) {
          if (error.slot_available) {
            setSlotRead({
              target,
              page: {
                ...availability,
                slots: [selectedSlot],
                terms: error.current_terms,
              },
            });
          } else {
            updateTarget({ ...target });
          }
          setFailure({
            message: "Confira o preço e a duração atualizados.",
            warning: true,
          });
          return;
        }
        if (result.status === 409 && result.error.code === "slot_unavailable") {
          updateTarget({ ...target });
          setFailure({
            message: "Este horário está indisponível. Escolha outro horário.",
            warning: true,
          });
          return;
        }
        if (
          result.status === 404 ||
          (result.status === 409 && result.error.code === "time_zone_changed")
        ) {
          reloadChangedOptions();
          return;
        }
      }
      setFailure({ message: genericFailure });
    } catch {
      if (!request.signal.aborted) setFailure({ message: genericFailure });
    } finally {
      request.finish();
    }
  }

  return (
    <Modal
      open
      title={origin ? "Reagendar agendamento" : "Novo agendamento"}
      description={
        origin
          ? `${origin.client_name} · ${origin.service_name} · ${bookingStartLabel(origin.starts_at, initialTimeZone)}`
          : undefined
      }
      onClose={close}
      closeDisabled={submitting}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      {confirmed ? (
        <>
          <Feedback
            variant="success"
            title={
              origin
                ? "Agendamento reagendado"
                : confirmed.appointment.state === "scheduled"
                  ? "Agendamento confirmado"
                  : "Agendamento localizado"
            }
          >
            <p>
              {confirmed.appointment.service_name} com{" "}
              {confirmed.appointment.professional_name}.
            </p>
            <ConfirmedTime booking={confirmed} />
            {confirmed.scheduleChanged ? (
              <p>O horário foi alterado após a primeira confirmação.</p>
            ) : null}
          </Feedback>
          <ModalActions>
            <Button variant="secondary" onClick={close}>
              Fechar
            </Button>
          </ModalActions>
        </>
      ) : (
        <form
          onSubmit={(event) => void submit(event)}
          className={styles.bookingForm}
        >
          {options === undefined ? (
            <p role="status">Carregando opções…</p>
          ) : null}
          {options === null ? (
            <Feedback
              variant="error"
              title="Não foi possível carregar as opções"
              action={
                <Button
                  variant="secondary"
                  onClick={() => {
                    setOptions(undefined);
                    setOptionsReload((value) => value + 1);
                  }}
                >
                  Tentar novamente
                </Button>
              }
            >
              Verifique sua conexão e tente novamente.
            </Feedback>
          ) : null}
          {options?.services.length === 0 ? (
            <p role="status">Nenhum serviço disponível para agendar.</p>
          ) : null}
          <SelectField
            label="Serviço"
            value={target.serviceId}
            disabled={disabled || !options?.services.length}
            onChange={(event) => {
              const serviceId = event.currentTarget.value;
              const service = options?.services.find(
                (item) => item.id === serviceId,
              );
              updateTarget({
                ...target,
                serviceId,
                professionalId:
                  professionalId ??
                  (service?.professionals.some(
                    (item) => item.id === target.professionalId,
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
                updateTarget({
                  ...target,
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
          <TextField
            label="Data do agendamento"
            type="date"
            value={target.date}
            disabled={disabled}
            onChange={(event) =>
              updateTarget({ ...target, date: event.currentTarget.value })
            }
          />
          {validTarget && !currentSlots && canWrite && !stale ? (
            <p role="status">Carregando horários…</p>
          ) : null}
          {validTarget && currentSlots && !availability ? (
            <Feedback
              variant="error"
              title="Não foi possível consultar os horários"
              action={
                <Button
                  variant="secondary"
                  disabled={disabled}
                  onClick={() => updateTarget({ ...target })}
                >
                  Tentar novamente
                </Button>
              }
            >
              Verifique sua conexão e tente novamente.
            </Feedback>
          ) : null}
          {availability ? (
            <>
              <p>
                {formatOfferingPrice(availability.terms.price_cents)} ·{" "}
                {availability.terms.duration_minutes} min
              </p>
              <p>Horários no fuso {availability.time_zone}</p>
              {availability.slots.length ? (
                <BookingSlots
                  slots={availability.slots}
                  timeZone={availability.time_zone}
                  selected={startsAt}
                  disabled={disabled}
                  onSelect={(start) => {
                    setStartsAt(start);
                    setFailure(undefined);
                  }}
                />
              ) : (
                <p role="status">Nenhum horário disponível neste dia.</p>
              )}
            </>
          ) : null}
          {!origin ? (
            <>
              <TextField
                label="Nome do cliente"
                value={name}
                disabled={disabled}
                onChange={(event) => setName(event.currentTarget.value)}
              />
              <BrazilianPhoneField
                label="Telefone"
                value={phone}
                disabled={disabled}
                onValueChange={setPhone}
              />
            </>
          ) : null}
          {stale ? (
            <Feedback
              variant="warning"
              title="O agendamento mudou."
              action={
                <Button variant="secondary" onClick={onRefreshAgenda}>
                  Atualizar agenda
                </Button>
              }
            >
              Carregue a versão atual para reagendar.
            </Feedback>
          ) : null}
          {failure ? (
            <Feedback
              title={failure.message}
              variant={failure.warning ? "warning" : "error"}
            >
              Confira os dados antes de tentar novamente.
            </Feedback>
          ) : null}
          <ModalActions compactOnNarrowScreens>
            <Button onClick={close} variant="secondary" disabled={submitting}>
              Cancelar
            </Button>
            <Button
              type="submit"
              disabled={disabled || !selectedSlot || !validClient}
            >
              {origin
                ? submitting
                  ? "Reagendando…"
                  : "Reagendar"
                : submitting
                  ? "Agendando…"
                  : "Agendar"}
            </Button>
          </ModalActions>
        </form>
      )}
    </Modal>
  );
}

function staleReservationCode(code: string) {
  return code === "appointment_changed" || code === "appointment_not_found";
}

function ConfirmedTime({ booking }: { booking: AgendaBooking }) {
  return (
    <p>
      <time dateTime={booking.appointment.starts_at}>
        {bookingStartLabel(booking.appointment.starts_at, booking.time_zone)}
      </time>{" "}
      no fuso {booking.time_zone}.
    </p>
  );
}

function bookingStartLabel(startsAt: string, timeZone: string) {
  const { civilDate, time } = agendaTimeFormatters(timeZone);
  const start = new Date(startsAt);
  return `${civilDate.format(start)} às ${time.format(start)}`;
}
