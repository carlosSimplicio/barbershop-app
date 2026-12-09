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
import type { ReschedulingConfirmation } from "@/lib/establishment/public-appointment-rescheduling-api";
import {
  formatBookingWait,
  isBookingPhoneComplete,
} from "@/lib/establishment/public-booking";

import styles from "./public-appointment-lookup.module.css";
import {
  formatRescheduledStart,
  PublicReschedulingEditor,
} from "./public-rescheduling-editor";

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
  onReschedule: (
    selection: AppointmentSelection,
    trigger: HTMLButtonElement,
  ) => void;
  busy: boolean;
};

type AppointmentDetailsProps = AppointmentSelection & { actions?: ReactNode };

const cancellationMessages = {
  changed: {
    title: "Agendamento atualizado",
    message: "Consulte novamente para conferir os dados atuais da reserva.",
  },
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

export function PublicAppointmentLookup({ slug }: Props) {
  return <LookupForm key={slug} slug={slug} />;
}

function LookupForm({ slug }: Props) {
  const titleId = useId();
  const sectionRef = useRef<HTMLElement>(null);
  const phoneRef = useRef<HTMLInputElement>(null);
  const resultsRef = useRef<HTMLDivElement>(null);
  const cancellationTrigger = useRef<HTMLButtonElement | null>(null);
  const reschedulingTrigger = useRef<HTMLButtonElement | null>(null);
  const focusOrigin = useRef<FocusOrigin | null>(null);
  const active = useRef<AbortController | null>(null);
  const [phone, setPhone] = useState("");
  const [invalidPhone, setInvalidPhone] = useState(false);
  const [loaded, setLoaded] = useState<LoadedPages>();
  const [activity, setActivity] = useState<Activity>({ state: "idle" });
  const [cancellation, setCancellation] = useState<Cancellation>();
  const [cancellationConfirmed, setCancellationConfirmed] = useState(false);
  const [rescheduling, setRescheduling] = useState<AppointmentSelection>();
  const [reschedulingSubmitting, setReschedulingSubmitting] = useState(false);
  const [reschedulingResult, setReschedulingResult] =
    useState<ReschedulingConfirmation>();
  const loading = activity.state === "loading";
  const cancellationSubmitting = cancellation?.state === "submitting";
  const submitting = cancellationSubmitting || reschedulingSubmitting;
  const busy = loading || submitting || rescheduling !== undefined;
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
      reschedulingTrigger.current = null;
      setRescheduling(undefined);
      setReschedulingResult(undefined);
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
    if (active.current || rescheduling) return;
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
    if (active.current || rescheduling) return;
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
    if (active.current || rescheduling) return;
    if (!isBookingPhoneComplete(phone)) {
      setInvalidPhone(true);
      phoneRef.current?.focus();
      return;
    }
    setLoaded(undefined);
    setCancellationConfirmed(false);
    setReschedulingResult(undefined);
    void requestPage({ position: 0 });
  }

  function openCancellation(
    selection: AppointmentSelection,
    trigger: HTMLButtonElement,
  ) {
    if (active.current || rescheduling) return;
    cancellationTrigger.current = trigger;
    setCancellationConfirmed(false);
    setCancellation({ ...selection, state: "ready" });
  }

  function closeCancellation() {
    if (!active.current) setCancellation(undefined);
  }

  function openRescheduling(
    selection: AppointmentSelection,
    trigger: HTMLButtonElement,
  ) {
    if (active.current || cancellation || rescheduling) return;
    reschedulingTrigger.current = trigger;
    setCancellationConfirmed(false);
    setReschedulingResult(undefined);
    setRescheduling(selection);
  }

  function closeRescheduling() {
    if (!reschedulingSubmitting) setRescheduling(undefined);
  }

  function clearRescheduledPages() {
    // A changed start invalidates the order of cached pages and their cursors.
    setLoaded(undefined);
    setActivity({ state: "idle" });
    setRescheduling(undefined);
  }

  async function confirmCancellation() {
    if (!cancellation || !canConfirm || active.current) return;
    const controller = new AbortController();
    active.current = controller;
    const { item, startsAtLabel } = cancellation;
    const selection = { item, startsAtLabel };
    setCancellation({ ...selection, state: "submitting" });
    const { id, version } = item;
    const outcome = await cancelPublicAppointment(
      slug,
      { phone, appointment_id: id, version },
      controller.signal,
    );
    if (active.current !== controller) return;
    active.current = null;
    if (outcome.state !== "confirmed") {
      if (outcome.state === "changed") {
        setLoaded(undefined);
        setActivity({ state: "idle" });
      }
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
      {reschedulingResult ? (
        <Feedback variant="success" title="Agendamento reagendado.">
          <p className={styles.rescheduleSummary}>
            {reschedulingResult.reservation.service_name} com{" "}
            {reschedulingResult.reservation.professional_name}
          </p>
          <p>
            {formatRescheduledStart(
              reschedulingResult.reservation.starts_at,
              reschedulingResult.time_zone,
            )}
          </p>
        </Feedback>
      ) : null}
      {loaded ? (
        <LookupResults
          resultsRef={resultsRef}
          loaded={loaded}
          busy={busy}
          onPrevious={() => showPage(loaded.index - 1)}
          onNext={showNext}
          onCancel={openCancellation}
          onReschedule={openRescheduling}
        />
      ) : null}
      <Modal
        open={rescheduling !== undefined}
        title="Reagendar agendamento"
        onClose={closeRescheduling}
        closeDisabled={reschedulingSubmitting}
        returnFocusRef={reschedulingTrigger}
        fallbackFocusRef={phoneRef}
      >
        {rescheduling ? (
          <PublicReschedulingEditor
            slug={slug}
            phone={phone}
            appointmentID={rescheduling.item.id}
            onClose={closeRescheduling}
            onRefresh={clearRescheduledPages}
            onBusyChange={setReschedulingSubmitting}
            onConfirmed={(confirmation) => {
              setReschedulingResult(confirmation);
              clearRescheduledPages();
            }}
          />
        ) : null}
      </Modal>
      <Modal
        open={Boolean(cancellation)}
        title="Cancelar agendamento?"
        onClose={closeCancellation}
        closeDisabled={cancellationSubmitting}
        returnFocusRef={cancellationTrigger}
        fallbackFocusRef={loaded ? resultsRef : phoneRef}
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
                  ? `Aguarde ${formatBookingWait(cancellation.retryAfterSeconds)} antes de tentar novamente.`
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
  onReschedule,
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
                <>
                  <Button
                    variant="secondary"
                    disabled={busy}
                    aria-label={`Reagendar ${item.service_name} com ${item.professional_name} em ${startsAtLabel}`}
                    onClick={(event) =>
                      onReschedule({ item, startsAtLabel }, event.currentTarget)
                    }
                  >
                    Reagendar
                  </Button>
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
                </>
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
