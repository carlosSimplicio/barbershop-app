"use client";

import { useState, type FormEvent, type RefObject } from "react";

import {
  BrazilianPhoneField,
  Button,
  Feedback,
  TextField,
} from "@/components/ui";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import { isBookingPhoneComplete } from "@/lib/establishment/public-booking";
import {
  confirmPublicBooking,
  type BookingConfirmation,
  type BookingInput,
  type BookingResult,
  type BookingTerms,
} from "@/lib/establishment/public-booking-api";

import styles from "./public-booking.module.css";

type SelectedBooking = Omit<BookingInput, "name" | "phone" | "operation_key">;
type Failure = Exclude<BookingResult, { state: "confirmed" }>;
export type BookingDraft = { name: string; phone: string };
export type BookingAttempt = { body: string; key: string };
type Props = {
  slug: string;
  selection?: SelectedBooking;
  selectionScope: string;
  draft: BookingDraft;
  onDraftChange: (draft: BookingDraft) => void;
  attemptRef: RefObject<BookingAttempt | undefined>;
  onBusyChange: (pending: boolean) => void;
  onConfirmed: (booking: BookingConfirmation) => void;
  onTerms: (terms: BookingTerms) => void;
  onSlotConflict: () => void;
};

const messages = {
  slot: "Este horário já não está disponível. Escolha outro horário.",
  unavailable: "A agenda deste estabelecimento está indisponível.",
  changed:
    "As opções de agendamento mudaram. Atualize as opções e escolha um horário.",
  limited:
    "Limite de tentativas atingido. Aguarde alguns instantes e tente novamente.",
  conflict:
    "Esta tentativa já foi confirmada com outros dados. Confira sua seleção.",
  canceled:
    "Este agendamento não está mais ativo. Escolha outro horário para agendar novamente.",
  invalid: "Confira seu nome e telefone antes de tentar novamente.",
  error:
    "Não foi possível confirmar o agendamento. Tente novamente com os mesmos dados.",
} satisfies Record<Exclude<Failure["state"], "terms">, string>;

export function BookingCustomerForm({
  slug,
  selection,
  selectionScope,
  draft,
  onDraftChange,
  attemptRef,
  onBusyChange,
  onConfirmed,
  onTerms,
  onSlotConflict,
}: Props) {
  const { name, phone } = draft;
  const [failure, setFailure] = useState<{
    result: Failure;
    start: string;
    scope: string;
  }>();
  const { begin, submitting } = useMutationRequest(onBusyChange);
  const visibleFailure =
    failure?.scope === selectionScope &&
    (!selection || failure.start === selection.starts_at)
      ? failure.result
      : undefined;
  const validPhone = isBookingPhoneComplete(phone);
  const validName = name.trim() !== "" && !name.includes("\0");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (
      !selection ||
      !validName ||
      !validPhone ||
      visibleFailure?.state === "unavailable"
    )
      return;
    const request = begin();
    if (!request) return;
    try {
      const body = { ...selection, name: name.trim(), phone };
      const fingerprint = JSON.stringify(body);
      if (attemptRef.current?.body !== fingerprint)
        attemptRef.current = { body: fingerprint, key: crypto.randomUUID() };
      const result = await confirmPublicBooking(
        slug,
        { ...body, operation_key: attemptRef.current.key },
        request.signal,
      );
      if (request.signal.aborted) return;
      if (result.state === "confirmed") {
        attemptRef.current = undefined;
        onDraftChange({ name: "", phone: "" });
        setFailure(undefined);
        onConfirmed(result.booking);
        return;
      }
      // A canceled reservation keeps its key; a new booking needs a fresh one.
      if (result.state === "canceled") attemptRef.current = undefined;
      setFailure({ result, start: selection.starts_at, scope: selectionScope });
      if (result.state === "terms") onTerms(result.terms);
      if (
        result.state === "slot" ||
        result.state === "canceled" ||
        result.state === "changed" ||
        (result.state === "terms" && !result.slotAvailable)
      )
        onSlotConflict();
    } catch {
      if (!request.signal.aborted)
        setFailure({
          result: { state: "error" },
          start: selection.starts_at,
          scope: selectionScope,
        });
    } finally {
      request.finish();
    }
  }

  if (!selection && !name && !phone && !visibleFailure) return null;
  return (
    <form
      className={styles.selector}
      onSubmit={submit}
      aria-label="Confirmar reserva"
    >
      <TextField
        label="Nome"
        value={name}
        autoComplete="name"
        required
        disabled={submitting}
        onChange={(event) =>
          onDraftChange({ ...draft, name: event.target.value })
        }
      />
      <BrazilianPhoneField
        label="Telefone"
        value={phone}
        required
        disabled={submitting}
        onValueChange={(value) => onDraftChange({ ...draft, phone: value })}
      />
      {visibleFailure?.state === "terms" ? (
        <Feedback title="O preço ou a duração mudou" variant="warning">
          {visibleFailure.slotAvailable
            ? "Confira os novos termos e confirme novamente."
            : "Confira os novos termos e escolha outro horário."}
        </Feedback>
      ) : visibleFailure ? (
        <Feedback title="Agendamento pendente" variant="error">
          {messages[visibleFailure.state]}
        </Feedback>
      ) : null}
      <Button
        type="submit"
        disabled={
          submitting ||
          !selection ||
          !validName ||
          !validPhone ||
          visibleFailure?.state === "unavailable"
        }
      >
        {submitting ? "Confirmando…" : "Confirmar agendamento"}
      </Button>
    </form>
  );
}
