"use client";

import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import type { FormEvent, Ref } from "react";
import { flushSync } from "react-dom";

import {
  BrazilianPhoneField,
  Button,
  Feedback,
  RecordList,
  RecordSummary,
} from "@/components/ui";
import {
  lookupPublicAppointments,
  type ReadyAppointmentLookup,
} from "@/lib/establishment/public-appointment-lookup-api";
import { isBookingPhoneComplete } from "@/lib/establishment/public-booking";

import styles from "./public-appointment-lookup.module.css";

type Props = { slug: string };

type PageCursors = readonly (string | undefined)[];

type DisplayedPage = ReadyAppointmentLookup & { cursors: PageCursors };

type FocusOrigin = { element: Element | null; withinLookup: boolean };

type Activity =
  | { state: "idle" | "loading" }
  | { state: "limited" | "error"; cursors: PageCursors };

type LookupResultsProps = {
  displayed: DisplayedPage;
  resultsRef: Ref<HTMLDivElement>;
  requestPage: (cursors: PageCursors) => Promise<void>;
  loading: boolean;
};

export function PublicAppointmentLookup({ slug }: Props) {
  return <LookupForm key={slug} slug={slug} />;
}

function LookupForm({ slug }: Props) {
  const titleId = useId();
  const sectionRef = useRef<HTMLElement>(null);
  const phoneRef = useRef<HTMLInputElement>(null);
  const resultsRef = useRef<HTMLDivElement>(null);
  const focusOrigin = useRef<FocusOrigin | null>(null);
  const active = useRef<AbortController | null>(null);
  const [phone, setPhone] = useState("");
  const [invalidPhone, setInvalidPhone] = useState(false);
  const [displayed, setDisplayed] = useState<DisplayedPage>();
  const [activity, setActivity] = useState<Activity>({ state: "idle" });
  const loading = activity.state === "loading";

  const cancel = useCallback(() => {
    const request = active.current;
    active.current = null;
    request?.abort();
  }, []);
  const changePhone = useCallback(
    (nextPhone: string) => {
      cancel();
      setPhone(nextPhone);
      setInvalidPhone(false);
      setDisplayed(undefined);
      setActivity({ state: "idle" });
    },
    [cancel],
  );

  useEffect(() => {
    // Clear private form state before the browser can freeze the page for history navigation.
    const hide = () => flushSync(() => changePhone(""));
    window.addEventListener("pagehide", hide);
    return () => {
      window.removeEventListener("pagehide", hide);
      cancel();
    };
  }, [cancel, changePhone]);

  useLayoutEffect(() => {
    const origin = focusOrigin.current;
    focusOrigin.current = null;
    const focused = document.activeElement;
    if (
      displayed &&
      origin &&
      (focused === origin.element ||
        (focused === document.body && origin.withinLookup))
    ) {
      resultsRef.current?.focus();
    }
  }, [displayed]);

  async function requestPage(cursors: PageCursors) {
    if (active.current) return;
    const controller = new AbortController();
    const focused = document.activeElement;
    const origin: FocusOrigin = {
      element: focused,
      withinLookup: sectionRef.current?.contains(focused) ?? false,
    };
    active.current = controller;
    setActivity({ state: "loading" });
    const result = await lookupPublicAppointments(
      slug,
      { phone, cursor: cursors.at(-1) },
      controller.signal,
    );
    if (active.current !== controller) return;
    active.current = null;
    if (result.state === "ready") {
      focusOrigin.current = origin;
      setDisplayed({ ...result, cursors });
      setActivity({ state: "idle" });
    } else {
      setActivity({ state: result.state, cursors });
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (active.current) return;
    if (!isBookingPhoneComplete(phone)) {
      setInvalidPhone(true);
      phoneRef.current?.focus();
      return;
    }
    setDisplayed(undefined);
    void requestPage([undefined]);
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
          error={invalidPhone ? "Informe um telefone com DDD." : undefined}
          label="Telefone com DDD"
          onValueChange={changePhone}
          ref={phoneRef}
          required
          value={phone}
        />
        <Button disabled={loading} type="submit">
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
              onClick={() => void requestPage(activity.cursors)}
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
      {displayed ? (
        <LookupResults
          resultsRef={resultsRef}
          displayed={displayed}
          loading={loading}
          requestPage={requestPage}
        />
      ) : null}
    </section>
  );
}

function LookupResults({
  displayed: { page, cursors, dateFormat },
  resultsRef,
  requestPage,
  loading,
}: LookupResultsProps) {
  const hasPrevious = cursors.length > 1;
  const next = page.next_cursor;
  return (
    <>
      <RecordList
        ref={resultsRef}
        role="region"
        aria-label="Resultados da consulta"
        aria-busy={loading}
        tabIndex={-1}
        emptyMessage={
          hasPrevious
            ? "Não há mais agendamentos nesta página."
            : "Nenhum próximo agendamento encontrado."
        }
        getKey={(item) => item.id}
        items={page.appointments}
        label="Próximos agendamentos"
        renderItem={(item) => (
          <RecordSummary title={item.service_name}>
            <span>com {item.professional_name}</span>
            <span>
              <time dateTime={item.starts_at}>
                {dateFormat.format(new Date(item.starts_at))}
              </time>
            </span>
          </RecordSummary>
        )}
      />
      {hasPrevious || next ? (
        <nav aria-label="Páginas de agendamentos" className={styles.pagination}>
          <Button
            variant="secondary"
            disabled={loading || !hasPrevious}
            onClick={() => void requestPage(cursors.slice(0, -1))}
          >
            Anterior
          </Button>
          <span aria-live="polite">Página {cursors.length}</span>
          <Button
            variant="secondary"
            disabled={loading || !next}
            onClick={() => void requestPage([...cursors, next])}
          >
            Próxima
          </Button>
        </nav>
      ) : null}
    </>
  );
}
