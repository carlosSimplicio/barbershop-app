"use client";

import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import type { FormEvent, ReactNode, Ref } from "react";
import { flushSync } from "react-dom";

import {
  BrazilianPhoneField,
  Button,
  Feedback,
  Modal,
  ModalActions,
  RecordList,
  RecordSummary,
} from "@/components/ui";
import {
  cancelPublicAppointment,
  type AppointmentCancellationFailure,
} from "@/lib/establishment/public-appointment-cancellation-api";
import {
  lookupPublicAppointments,
  type ReadyAppointmentLookup,
} from "@/lib/establishment/public-appointment-lookup-api";
import { isBookingPhoneComplete } from "@/lib/establishment/public-booking";

import styles from "./public-appointment-lookup.module.css";

type Props = { slug: string };

type PageRequest = { position: number; cursor?: string };

type LoadedPages = {
  pages: readonly ReadyAppointmentLookup[];
  index: number;
};

type FocusOrigin = { element: Element | null; withinLookup: boolean };

type Activity =
  | { state: "idle" | "loading" }
  | { state: "limited" | "error"; request: PageRequest };

type Appointment = ReadyAppointmentLookup["page"]["appointments"][number];

type AppointmentSelection = { item: Appointment; startsAtLabel: string };

type Cancellation = AppointmentSelection &
  ({ state: "ready" | "submitting" } | AppointmentCancellationFailure);

type LookupResultsProps = {
  loaded: LoadedPages;
  resultsRef: Ref<HTMLDivElement>;
  onPrevious: () => void;
  onNext: () => void;
  onCancel: (
    selection: AppointmentSelection,
    trigger: HTMLButtonElement,
  ) => void;
  busy: boolean;
};

type AppointmentDetailsProps = AppointmentSelection & { actions?: ReactNode };

const cancellationMessages = {
  deadline: {
    title: "Prazo para cancelamento encerrado",
    message: "O prazo definido pelo estabelecimento já passou.",
  },
  schedule_unavailable: {
    title: "Agenda indisponível",
    message: "O estabelecimento está com a agenda fechada para alterações.",
  },
  unavailable: {
    title: "Agendamento indisponível",
    message: "Consulte novamente para ver seus próximos agendamentos.",
  },
  limited: {
    title: "Limite de tentativas atingido",
    message: "Aguarde antes de tentar novamente.",
  },
  error: {
    title: "Não foi possível cancelar o agendamento",
    message: "Tente novamente em instantes.",
  },
} satisfies Record<
  AppointmentCancellationFailure["state"],
  { title: string; message: string }
>;

const secondsPerMinute = 60;
const minuteFormat = new Intl.NumberFormat("pt-BR", {
  style: "unit",
  unit: "minute",
  unitDisplay: "long",
});
const secondFormat = new Intl.NumberFormat("pt-BR", {
  style: "unit",
  unit: "second",
  unitDisplay: "long",
});

function formatCancellationWait(totalSeconds: number) {
  const minutes = Math.floor(totalSeconds / secondsPerMinute);
  const seconds = totalSeconds % secondsPerMinute;
  if (minutes === 0) return secondFormat.format(seconds);

  const duration = minuteFormat.format(minutes);
  return seconds === 0
    ? duration
    : `${duration} e ${secondFormat.format(seconds)}`;
}

export function PublicAppointmentLookup({ slug }: Props) {
  return <LookupForm key={slug} slug={slug} />;
}

function LookupForm({ slug }: Props) {
  const titleId = useId();
  const sectionRef = useRef<HTMLElement>(null);
  const phoneRef = useRef<HTMLInputElement>(null);
  const resultsRef = useRef<HTMLDivElement>(null);
  const cancellationTrigger = useRef<HTMLButtonElement | null>(null);
  const focusOrigin = useRef<FocusOrigin | null>(null);
  const active = useRef<AbortController | null>(null);
  const [phone, setPhone] = useState("");
  const [invalidPhone, setInvalidPhone] = useState(false);
  const [loaded, setLoaded] = useState<LoadedPages>();
  const [activity, setActivity] = useState<Activity>({ state: "idle" });
  const [cancellation, setCancellation] = useState<Cancellation>();
  const [cancellationConfirmed, setCancellationConfirmed] = useState(false);
  const loading = activity.state === "loading";
  const submitting = cancellation?.state === "submitting";
  const busy = loading || submitting;
  const cancellationState = cancellation?.state;
  const cancellationMessage =
    cancellationState &&
    cancellationState !== "ready" &&
    cancellationState !== "submitting"
      ? cancellationMessages[cancellationState]
      : null;
  const canConfirm =
    cancellationState === "ready" ||
    cancellationState === "limited" ||
    cancellationState === "error";

  const abortPendingRequest = useCallback(() => {
    const request = active.current;
    active.current = null;
    request?.abort();
  }, []);
  const changePhone = useCallback(
    (nextPhone: string) => {
      abortPendingRequest();
      setPhone(nextPhone);
      setInvalidPhone(false);
      setLoaded(undefined);
      setActivity({ state: "idle" });
      cancellationTrigger.current = null;
      setCancellation(undefined);
      setCancellationConfirmed(false);
    },
    [abortPendingRequest],
  );

  useEffect(() => {
    // Clear private form state before the browser can freeze the page for history navigation.
    const hide = () => flushSync(() => changePhone(""));
    window.addEventListener("pagehide", hide);
    return () => {
      window.removeEventListener("pagehide", hide);
      abortPendingRequest();
    };
  }, [abortPendingRequest, changePhone]);

  useLayoutEffect(() => {
    const origin = focusOrigin.current;
    focusOrigin.current = null;
    const focused = document.activeElement;
    if (
      loaded &&
      origin &&
      (focused === origin.element ||
        (focused === document.body && origin.withinLookup))
    ) {
      resultsRef.current?.focus();
    }
  }, [loaded]);

  function captureFocusOrigin(): FocusOrigin {
    const focused = document.activeElement;
    return {
      element: focused,
      withinLookup: sectionRef.current?.contains(focused) ?? false,
    };
  }

  async function requestPage(request: PageRequest) {
    if (active.current) return;
    const controller = new AbortController();
    const origin = captureFocusOrigin();
    active.current = controller;
    setActivity({ state: "loading" });
    const result = await lookupPublicAppointments(
      slug,
      { phone, cursor: request.cursor },
      controller.signal,
    );
    if (active.current !== controller) return;
    active.current = null;
    if (result.state === "ready") {
      focusOrigin.current = origin;
      setLoaded((current) => ({
        pages: [...(current?.pages ?? []).slice(0, request.position), result],
        index: request.position,
      }));
      setActivity({ state: "idle" });
    } else {
      setActivity({ state: result.state, request });
    }
  }

  // Each request consumes the phone quota, so revisiting a loaded page reads it from memory.
  function showPage(index: number) {
    if (active.current) return;
    focusOrigin.current = captureFocusOrigin();
    setActivity({ state: "idle" });
    setLoaded((current) => current && { ...current, index });
  }

  function showNext() {
    if (!loaded) return;
    const position = loaded.index + 1;
    if (position < loaded.pages.length) {
      showPage(position);
      return;
    }
    const cursor = loaded.pages[loaded.index].page.next_cursor;
    if (cursor) void requestPage({ position, cursor });
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (active.current) return;
    if (!isBookingPhoneComplete(phone)) {
      setInvalidPhone(true);
      phoneRef.current?.focus();
      return;
    }
    setLoaded(undefined);
    setCancellationConfirmed(false);
    void requestPage({ position: 0 });
  }

  function openCancellation(
    selection: AppointmentSelection,
    trigger: HTMLButtonElement,
  ) {
    if (active.current) return;
    cancellationTrigger.current = trigger;
    setCancellationConfirmed(false);
    setCancellation({ ...selection, state: "ready" });
  }

  function closeCancellation() {
    if (!active.current) setCancellation(undefined);
  }

  async function confirmCancellation() {
    if (!cancellation || !canConfirm || active.current) return;
    const controller = new AbortController();
    active.current = controller;
    const { item, startsAtLabel } = cancellation;
    const selection = { item, startsAtLabel };
    setCancellation({ ...selection, state: "submitting" });
    const { id } = item;
    const outcome = await cancelPublicAppointment(
      slug,
      { phone, appointment_id: id },
      controller.signal,
    );
    if (active.current !== controller) return;
    active.current = null;
    if (outcome.state !== "confirmed") {
      setCancellation({ ...selection, ...outcome });
      return;
    }
    setLoaded(
      (current) =>
        current && {
          ...current,
          pages: current.pages.map((result) => ({
            ...result,
            page: {
              ...result.page,
              appointments: result.page.appointments.filter(
                (item) => item.id !== id,
              ),
            },
          })),
        },
    );
    setCancellation(undefined);
    setCancellationConfirmed(true);
  }

  return (
    <section
      ref={sectionRef}
      aria-labelledby={titleId}
      className={styles.lookup}
    >
      <h2 id={titleId}>Meus agendamentos</h2>
      <form
        aria-labelledby={titleId}
        className={styles.form}
        method="post"
        noValidate
        onSubmit={submit}
      >
        <BrazilianPhoneField
          autoComplete="off"
          disabled={submitting}
          error={invalidPhone ? "Informe um telefone com DDD." : undefined}
          label="Telefone com DDD"
          onValueChange={changePhone}
          ref={phoneRef}
          required
          value={phone}
        />
        <Button disabled={busy} type="submit">
          Consultar
        </Button>
      </form>
      {loading ? (
        <p className={styles.status} role="status">
          Consultando agendamentos…
        </p>
      ) : null}
      {activity.state === "error" || activity.state === "limited" ? (
        <Feedback
          variant={activity.state === "limited" ? "warning" : "error"}
          title={
            activity.state === "limited"
              ? "Limite de consultas atingido"
              : "Não foi possível consultar os agendamentos"
          }
          action={
            <Button
              variant="secondary"
              disabled={submitting}
              onClick={() => void requestPage(activity.request)}
            >
              Tentar novamente
            </Button>
          }
        >
          {activity.state === "limited"
            ? "Aguarde alguns minutos antes de consultar novamente."
            : "Tente novamente em instantes."}
        </Feedback>
      ) : null}
      <p
        className={styles.status}
        role="status"
        aria-label="Resultado do cancelamento"
      >
        {cancellationConfirmed ? "Agendamento cancelado." : null}
      </p>
      {loaded ? (
        <LookupResults
          resultsRef={resultsRef}
          loaded={loaded}
          busy={busy}
          onPrevious={() => showPage(loaded.index - 1)}
          onNext={showNext}
          onCancel={openCancellation}
        />
      ) : null}
      <Modal
        open={Boolean(cancellation)}
        title="Cancelar agendamento?"
        onClose={closeCancellation}
        closeDisabled={submitting}
        returnFocusRef={cancellationTrigger}
        fallbackFocusRef={resultsRef}
      >
        {cancellation ? (
          <>
            <AppointmentDetails
              item={cancellation.item}
              startsAtLabel={cancellation.startsAtLabel}
            />
            {cancellationMessage ? (
              <Feedback
                variant={cancellationState === "error" ? "error" : "warning"}
                title={cancellationMessage.title}
              >
                {cancellation?.state === "limited" &&
                cancellation.retryAfterSeconds !== undefined
                  ? `Aguarde ${formatCancellationWait(cancellation.retryAfterSeconds)} antes de tentar novamente.`
                  : cancellationMessage.message}
              </Feedback>
            ) : null}
            <ModalActions>
              <Button
                variant="secondary"
                disabled={submitting}
                onClick={closeCancellation}
              >
                Voltar
              </Button>
              <Button
                disabled={!canConfirm}
                onClick={() => void confirmCancellation()}
              >
                {submitting ? "Cancelando…" : "Confirmar"}
              </Button>
            </ModalActions>
          </>
        ) : null}
      </Modal>
    </section>
  );
}

function LookupResults({
  loaded: { pages, index },
  resultsRef,
  onPrevious,
  onNext,
  onCancel,
  busy,
}: LookupResultsProps) {
  const { page, dateFormat } = pages[index];
  const hasPrevious = index > 0;
  const next = page.next_cursor;
  return (
    <>
      <RecordList
        ref={resultsRef}
        role="region"
        aria-label="Resultados da consulta"
        aria-busy={busy}
        tabIndex={-1}
        emptyMessage={
          hasPrevious || next
            ? "Não há mais agendamentos nesta página."
            : "Nenhum próximo agendamento encontrado."
        }
        getKey={(item) => item.id}
        items={page.appointments}
        label="Próximos agendamentos"
        renderItem={(item) => {
          const startsAtLabel = dateFormat.format(new Date(item.starts_at));
          return (
            <AppointmentDetails
              item={item}
              startsAtLabel={startsAtLabel}
              actions={
                <Button
                  variant="secondary"
                  disabled={busy}
                  aria-label={`Cancelar agendamento de ${item.service_name} com ${item.professional_name} em ${startsAtLabel}`}
                  onClick={(event) =>
                    onCancel({ item, startsAtLabel }, event.currentTarget)
                  }
                >
                  Cancelar agendamento
                </Button>
              }
            />
          );
        }}
      />
      {hasPrevious || next ? (
        <nav aria-label="Páginas de agendamentos" className={styles.pagination}>
          <Button
            variant="secondary"
            disabled={busy || !hasPrevious}
            onClick={onPrevious}
          >
            Anterior
          </Button>
          <span aria-live="polite">Página {index + 1}</span>
          <Button variant="secondary" disabled={busy || !next} onClick={onNext}>
            Próxima
          </Button>
        </nav>
      ) : null}
    </>
  );
}

function AppointmentDetails({
  item,
  startsAtLabel,
  actions,
}: AppointmentDetailsProps) {
  return (
    <RecordSummary title={item.service_name} actions={actions}>
      <span>com {item.professional_name}</span>
      <span>
        <time dateTime={item.starts_at}>{startsAtLabel}</time>
      </span>
    </RecordSummary>
  );
}
