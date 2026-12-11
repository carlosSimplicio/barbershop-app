"use client";

import { useEffect, useMemo, useState } from "react";
import type { FormEvent, RefObject } from "react";

import {
  BrazilianPhoneField,
  Button,
  Feedback,
  LocalTimeField,
  Modal,
  ModalActions,
  SelectField,
  TextField,
} from "@/components/ui";
import type { ApiError } from "@/lib/api/client";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import {
  registerWalkIn,
  type AgendaPaymentMethod,
  type AgendaWalkInConfirmation,
} from "@/lib/appointments/agenda-api";
import {
  agendaInstantLabel,
  isAgendaAmount,
  isAgendaTimeZone,
  isAgendaWalkIn,
} from "@/lib/appointments/agenda-display";
import {
  parseReceiptDraft,
  receiptRequest,
} from "@/lib/appointments/agenda-receipt";
import { professionalWalkInDays } from "@/lib/appointments/walk-in-days";
import { formatMoneyInput, formatOfferingPrice } from "@/lib/catalog/money";
import {
  bookingLocalDate,
  isBookingPhoneComplete,
} from "@/lib/establishment/public-booking";
import {
  localTimeAt,
  localTimeFormatter,
  resolveLocalTime,
  type LocalTime,
} from "@/lib/time/local-time";

import {
  AgendaOfferingFields,
  type AgendaOffering,
} from "./agenda-offering-fields";
import { AgendaReceiptFields } from "./agenda-receipt-fields";
import styles from "./agenda-workspace.module.css";
import { useAgendaOptions } from "./use-agenda-options";

/** Server time read with the agenda, and the monotonic time at which it arrived. */
export type AgendaClockSample = { serverTime: number; receivedAt: number };

/** A draft whose last attempt may have been registered, with the key that recovers it. */
export type AgendaWalkInDraft = {
  target: AgendaOffering;
  day?: string;
  time: LocalTime;
  amount?: string;
  payment?: AgendaPaymentMethod;
  name: string;
  phone: string;
  attempt: WalkInAttempt;
};

type WalkInAttempt = { input: string; key: string };

type AgendaWalkInModalProps = {
  /** Server instant, in milliseconds, at which the modal was opened. */
  openedAt: number;
  clock: AgendaClockSample;
  listedDate: string;
  initialTimeZone: string;
  /** Present for a professional, who registers only for themself, today or yesterday. */
  professionalId?: string;
  /** Restores a draft whose outcome is unknown, so a repetition reuses its key. */
  pendingDraft?: AgendaWalkInDraft;
  canWrite: boolean;
  triggerRef: RefObject<HTMLButtonElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onClose: () => void;
  onRefreshAgenda: () => void;
  onPending: (draft: AgendaWalkInDraft | undefined) => void;
  onConfirmed: (confirmation: AgendaWalkInConfirmation) => void;
  onReadOnly: () => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
};

type WalkInFailure = { title: string; detail: string; warning?: boolean };

const temporaryFailure: WalkInFailure = {
  title: "Não foi possível registrar o atendimento.",
  detail:
    "Tente novamente. Repetir com os mesmos dados não duplica o registro.",
};
const reviewDetail = "Confira os dados antes de registrar.";
const pendingFailure: WalkInFailure = {
  title: "A última tentativa pode ter sido registrada.",
  detail:
    "Confira a Agenda antes de registrar. Repetir com os mesmos dados não duplica o registro.",
  warning: true,
};
// Keeps the professional's choice of day in step with the establishment's midnight.
const dayRefreshIntervalMs = 60_000;

export function AgendaWalkInModal({
  openedAt,
  clock,
  listedDate,
  initialTimeZone,
  professionalId,
  pendingDraft,
  canWrite,
  triggerRef,
  fallbackFocusRef,
  onClose,
  onRefreshAgenda,
  onPending,
  onConfirmed,
  onReadOnly,
  onSessionRefused,
}: AgendaWalkInModalProps) {
  const { options, setOptions, reloadOptions } =
    useAgendaOptions(onSessionRefused);
  const [target, setTarget] = useState<AgendaOffering>(
    pendingDraft?.target ?? {
      serviceId: "",
      professionalId: professionalId ?? "",
    },
  );
  // Server instant that defines today; it advances while the modal stays open.
  const [dayReference, setDayReference] = useState(openedAt);
  // A civil date, so a draft started before midnight keeps the day that was chosen.
  const [dayDraft, setDayDraft] = useState(
    () =>
      pendingDraft?.day ??
      (professionalId
        ? bookingLocalDate(new Date(openedAt), initialTimeZone)
        : undefined),
  );
  const [timeDraft, setTimeDraft] = useState(pendingDraft?.time);
  // Undefined until edited, so the amount follows the price of the chosen service.
  const [amountDraft, setAmountDraft] = useState(pendingDraft?.amount);
  const [payment, setPayment] = useState(pendingDraft?.payment);
  const [name, setName] = useState(pendingDraft?.name ?? "");
  const [phone, setPhone] = useState(pendingDraft?.phone ?? "");
  const [failure, setFailure] = useState<WalkInFailure | undefined>(
    pendingDraft && pendingFailure,
  );
  const [timeError, setTimeError] = useState<string>();
  const [confirmed, setConfirmed] = useState<AgendaWalkInConfirmation>();
  const [attempt, setAttempt] = useState(pendingDraft?.attempt);
  const { begin, submitting, isPending } = useMutationRequest();

  const timeZone = options?.time_zone ?? initialTimeZone;
  const formatter = useMemo(() => localTimeFormatter(timeZone), [timeZone]);
  const days = useMemo(
    () =>
      professionalId
        ? professionalWalkInDays(
            bookingLocalDate(new Date(dayReference), timeZone),
          )
        : undefined,
    [professionalId, dayReference, timeZone],
  );
  // A day left behind by midnight must be chosen again instead of being guessed.
  const day = days?.find(({ date }) => date === dayDraft)?.date;
  const fieldDay = days ? (day ?? days[0].date) : undefined;
  const time = useMemo(() => {
    const draft =
      timeDraft ?? localTimeAt(new Date(openedAt).toISOString(), formatter);
    // Resolve the time again because a reload may change the zone and a professional may change the day.
    const value =
      fieldDay && draft.value
        ? `${fieldDay}${draft.value.slice(fieldDay.length)}`
        : draft.value;
    return resolveLocalTime(value, formatter, draft.timestamp);
  }, [timeDraft, openedAt, formatter, fieldDay]);

  useEffect(() => {
    if (!professionalId) return;
    const interval = setInterval(
      () => setDayReference(serverTimeOf(clock)),
      dayRefreshIntervalMs,
    );
    return () => clearInterval(interval);
  }, [professionalId, clock]);

  const service = options?.services.find(({ id }) => id === target.serviceId);
  const validOffering = service?.professionals.some(
    ({ id }) => id === target.professionalId,
  );
  const receiptDraft = service && {
    amount: amountDraft ?? formatMoneyInput(service.price_cents),
    payment,
  };
  const receipt = receiptDraft && parseReceiptDraft(receiptDraft);
  const clientName = name.trim();
  const anonymous = clientName === "" && !/\d/.test(phone);
  const validClient =
    anonymous ||
    (clientName !== "" &&
      !clientName.includes("\0") &&
      isBookingPhoneComplete(phone));
  const disabled = submitting || !canWrite;
  const canConfirm =
    !disabled &&
    validOffering &&
    receipt &&
    time.timestamp &&
    validClient &&
    (!days || day);

  function close() {
    if (isPending()) return;
    // A record that may exist only appears in the list after a new read.
    if (failure === temporaryFailure) onRefreshAgenda();
    else onClose();
  }

  function reloadChangedOptions(title: string) {
    setTarget({ serviceId: "", professionalId: professionalId ?? "" });
    reloadOptions();
    setFailure({ title, detail: reviewDetail, warning: true });
  }

  function refuse(
    status: number | undefined,
    error: ApiError,
    current: WalkInAttempt,
  ) {
    const occurrence = error.fields?.find(
      ({ field }) => field === "occurred_at",
    );
    if (occurrence) {
      // The day may have changed since the modal was opened.
      if (occurrence.code === "outside_allowed_days")
        setDayReference(serverTimeOf(clock));
      setTimeError(occurrence.message);
      return;
    }
    if (error.fields?.some(({ field }) => field.startsWith("client."))) {
      setFailure({
        title: "Confira o nome e o telefone do cliente.",
        detail: "Informe um telefone brasileiro com DDD.",
        warning: true,
      });
      return;
    }
    if (error.code === "read_only") {
      onReadOnly();
      return;
    }
    const currentPrice =
      error.code === "price_changed" && "current_price_cents" in error
        ? error.current_price_cents
        : undefined;
    if (options && isAgendaAmount(currentPrice)) {
      setOptions({
        ...options,
        services: options.services.map((item) =>
          item.id === target.serviceId
            ? { ...item, price_cents: currentPrice }
            : item,
        ),
      });
      setFailure({
        title: "O preço do serviço mudou.",
        detail: `O preço atual do serviço é ${formatOfferingPrice(currentPrice)}. Confira o valor cobrado antes de registrar.`,
        warning: true,
      });
      return;
    }
    if (error.code === "time_zone_changed") {
      reloadChangedOptions("O fuso do estabelecimento mudou.");
      return;
    }
    if (status === 404) {
      reloadChangedOptions("O serviço não está mais disponível.");
      return;
    }
    failUncertainly(current);
  }

  /** Keeps the draft above the modal, since the record may exist without a response. */
  function failUncertainly(current: WalkInAttempt) {
    setFailure(temporaryFailure);
    onPending({
      target,
      day,
      time,
      amount: amountDraft,
      payment,
      name,
      phone,
      attempt: current,
    });
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!canConfirm || !service || !receipt || !time.timestamp) return;
    const request = begin();
    if (!request) return;
    const input = {
      professional_id: target.professionalId,
      service_id: target.serviceId,
      occurred_at: time.timestamp,
      time_zone: timeZone,
      expected_price_cents: service.price_cents,
      ...receiptRequest(receipt, service.price_cents),
      ...(anonymous ? {} : { client: { name: clientName, phone } }),
    };
    const fingerprint = JSON.stringify(input);
    const current =
      attempt?.input === fingerprint
        ? attempt
        : { input: fingerprint, key: crypto.randomUUID() };
    setAttempt(current);
    try {
      setFailure(undefined);
      setTimeError(undefined);
      const result = await registerWalkIn(
        { ...input, operation_key: current.key },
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
      if (result.state === "error") {
        refuse(result.status, result.error, current);
        return;
      }
      const confirmation = result.state === "success" ? result.data : undefined;
      const walkIn = confirmation?.walk_in;
      if (
        result.status === 201 &&
        confirmation &&
        isAgendaTimeZone(confirmation.time_zone) &&
        isAgendaWalkIn(walkIn) &&
        walkIn.professional_id === input.professional_id &&
        walkIn.service_id === input.service_id &&
        Date.parse(walkIn.occurred_at) === Date.parse(input.occurred_at)
      ) {
        setName("");
        setPhone("");
        setAttempt(undefined);
        setConfirmed(confirmation);
        onPending(undefined);
        onConfirmed(confirmation);
        return;
      }
      failUncertainly(current);
    } catch {
      if (!request.signal.aborted) failUncertainly(current);
    } finally {
      request.finish();
    }
  }

  return (
    <Modal
      open
      title="Registrar atendimento"
      description="Para encaixes e chegadas sem agendamento."
      onClose={close}
      closeDisabled={submitting}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      {confirmed ? (
        <>
          <Feedback variant="success" title="Atendimento registrado">
            <p>
              {confirmed.walk_in.service_name} com{" "}
              {confirmed.walk_in.professional_name},{" "}
              <time dateTime={confirmed.walk_in.occurred_at}>
                {agendaInstantLabel(
                  confirmed.walk_in.occurred_at,
                  confirmed.time_zone,
                )}
              </time>
              .
            </p>
            {bookingLocalDate(
              new Date(confirmed.walk_in.occurred_at),
              confirmed.time_zone,
            ) !== listedDate ? (
              <p>Selecione essa data na Agenda para consultar o registro.</p>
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
          <AgendaOfferingFields
            options={options}
            target={target}
            professionalId={professionalId}
            disabled={disabled}
            emptyMessage="Nenhum serviço disponível para registrar."
            onChange={(offering) => {
              setTarget(offering);
              setFailure(undefined);
            }}
            onReload={reloadOptions}
          />
          {days ? (
            <SelectField
              label="Dia"
              value={day ?? ""}
              required
              disabled={disabled}
              error={day ? undefined : "Escolha o dia novamente."}
              onChange={(event) => {
                setDayDraft(event.target.value);
                setTimeError(undefined);
              }}
            >
              {day ? null : (
                <option value="" disabled>
                  Selecione
                </option>
              )}
              {days.map(({ date, label }) => (
                <option key={date} value={date}>
                  {label}
                </option>
              ))}
            </SelectField>
          ) : null}
          <LocalTimeField
            label="Horário"
            draft={time}
            formatter={formatter}
            day={fieldDay}
            disabled={disabled}
            hint={`${fieldDay ? "No" : "Atual ou passado, no"} fuso ${timeZone}.`}
            error={
              timeError ??
              (time.timestamp
                ? undefined
                : "Informe um horário válido no fuso indicado.")
            }
            onChange={(draft) => {
              setTimeDraft(draft);
              setTimeError(undefined);
            }}
          />
          {receiptDraft ? (
            <AgendaReceiptFields
              draft={receiptDraft}
              editableAmount={!professionalId}
              disabled={disabled}
              onChange={(draft) => {
                if (draft.amount !== receiptDraft.amount)
                  setAmountDraft(draft.amount);
                setPayment(draft.payment);
              }}
            />
          ) : null}
          <p>Cliente opcional. Informe nome e telefone juntos.</p>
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
          {!canWrite ? (
            <Feedback variant="warning" title="Modo somente leitura">
              O acesso do estabelecimento está expirado.
            </Feedback>
          ) : null}
          {failure ? (
            <Feedback
              title={failure.title}
              variant={failure.warning ? "warning" : "error"}
            >
              {failure.detail}
            </Feedback>
          ) : null}
          <ModalActions compactOnNarrowScreens>
            <Button onClick={close} variant="secondary" disabled={submitting}>
              Cancelar
            </Button>
            <Button type="submit" disabled={!canConfirm}>
              {submitting ? "Registrando…" : "Registrar"}
            </Button>
          </ModalActions>
        </form>
      )}
    </Modal>
  );
}

/** Advances the server sample by the monotonic time elapsed since it arrived. */
function serverTimeOf(clock: AgendaClockSample) {
  return clock.serverTime + performance.now() - clock.receivedAt;
}
