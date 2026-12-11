"use client";

import { useEffect, useState } from "react";
import type { RefObject } from "react";

import {
  Button,
  Modal,
  ModalActions,
  RecordListPanel,
  RecordSummary,
} from "@/components/ui";
import { DEFAULT_PAGE_SIZE, FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  listAgendaHistory,
  type AgendaAppointment,
  type AgendaHistoryItem,
  type AgendaHistoryPage,
  type AgendaHistorySnapshot,
  type AgendaReceipt,
} from "@/lib/appointments/agenda-api";
import {
  agendaStates,
  agendaTimeFormatters,
  describeAgendaPayment,
  isAgendaReceipt,
  isAgendaTimeZone,
} from "@/lib/appointments/agenda-display";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  isBookingInstant,
  isBookingSlot,
  isRecord,
} from "@/lib/establishment/public-booking";

type AgendaHistoryModalProps = {
  origin: AgendaAppointment;
  triggerRef: RefObject<HTMLButtonElement | null>;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onClose: () => void;
  onSessionRefused: (requiresPasswordChange: boolean) => void;
};

const historyTitles = {
  state_change: "Alteração de estado",
  rescheduling: "Reagendamento",
  receipt_correction: "Correção do atendimento",
  receipt_void: "Registro financeiro anulado",
} satisfies Record<AgendaHistoryItem["kind"], string>;

type HistoryRead = {
  query: { offset: number };
  page?: AgendaHistoryPage;
};

export function AgendaHistoryModal({
  origin,
  triggerRef,
  fallbackFocusRef,
  onClose,
  onSessionRefused,
}: AgendaHistoryModalProps) {
  const [query, setQuery] = useState({ offset: FIRST_PAGE_OFFSET });
  const [read, setRead] = useState<HistoryRead>();
  const current = read?.query === query ? read : undefined;
  const page = current?.page;
  const format = page && agendaTimeFormatters(page.time_zone);

  useEffect(() => {
    const controller = new AbortController();
    void listAgendaHistory(origin.id, query.offset, controller.signal)
      .then((response) => {
        if (controller.signal.aborted) return;
        const requiresPassword =
          response.state === "error" &&
          response.error.code === "password_change_required";
        if (response.status === 401 || requiresPassword) {
          onSessionRefused(requiresPassword);
          return;
        }
        const data =
          response.state === "success" &&
          response.status === 200 &&
          isAgendaHistoryPage(response.data, origin.id, query.offset)
            ? response.data
            : undefined;
        setRead({ query, page: data });
      })
      .catch(() => {
        if (!controller.signal.aborted) setRead({ query });
      });
    return () => controller.abort();
  }, [origin.id, query, onSessionRefused]);

  return (
    <Modal
      open
      title="Histórico do agendamento"
      description={`${origin.client_name} · ${origin.service_name}`}
      onClose={onClose}
      returnFocusRef={triggerRef}
      fallbackFocusRef={fallbackFocusRef}
    >
      <RecordListPanel
        title="Alterações"
        label="Alterações do agendamento"
        paginationLabel="Páginas do histórico"
        view={
          page
            ? { status: "success", page }
            : { status: current ? "error" : "loading" }
        }
        busy={false}
        messages={{
          loading: "Carregando histórico…",
          empty: "Nenhuma alteração registrada.",
          errorTitle: "Não foi possível carregar o histórico",
          errorDescription: "Confira a lista ou tente novamente.",
        }}
        getKey={(item) => `${item.kind}:${item.id}`}
        renderItem={(item) => format && historyRow(item, format)}
        onRefresh={() => setQuery((previous) => ({ ...previous }))}
        onPageChange={(offset) => setQuery({ offset })}
      />
      <ModalActions>
        <Button variant="secondary" onClick={onClose}>
          Fechar
        </Button>
      </ModalActions>
    </Modal>
  );
}

function historyRow(
  item: AgendaHistoryItem,
  format: ReturnType<typeof agendaTimeFormatters>,
) {
  const changed = new Date(item.changed_at);
  return (
    <RecordSummary title={historyTitles[item.kind]}>
      <time dateTime={item.changed_at}>
        {format.civilDate.format(changed)} às {format.time.format(changed)}
      </time>
      <span>{historyActorLabel(item.actor)}</span>
      {historyDetails(item, format)}
    </RecordSummary>
  );
}

function historyDetails(
  item: AgendaHistoryItem,
  format: ReturnType<typeof agendaTimeFormatters>,
) {
  switch (item.kind) {
    case "state_change":
      return (
        <>
          <span>
            {agendaStates[item.previous_state]} → {agendaStates[item.new_state]}
          </span>
          {item.reason && <span>{item.reason}</span>}
        </>
      );
    case "rescheduling":
      return (
        <>
          <span>Antes · {describeSlot(item.before, format)}</span>
          <span>Depois · {describeSlot(item.after, format)}</span>
        </>
      );
    case "receipt_correction":
      return (
        <>
          <span>Antes · {describeReceipt(item.before)}</span>
          <span>Depois · {describeReceipt(item.after)}</span>
          <span>{item.reason}</span>
        </>
      );
    case "receipt_void":
      return (
        <>
          <span>{describeReceipt(item.receipt)}</span>
          <span>{item.reason}</span>
        </>
      );
  }
}

function describeReceipt(receipt: AgendaReceipt) {
  return `${describeAgendaPayment(receipt)} · Comissão ${formatOfferingPrice(receipt.commission_amount_cents)}`;
}

function historyActorLabel(actor: AgendaHistoryItem["actor"]) {
  if (actor.source === "client") return "Cliente";
  const author =
    actor.role === "owner"
      ? "Proprietário"
      : (actor.professional_name ?? "Profissional");
  return actor.source === "block" ? `Bloqueio · ${author}` : author;
}

function describeSlot(
  slot: AgendaHistorySnapshot,
  format: ReturnType<typeof agendaTimeFormatters>,
) {
  const start = new Date(slot.starts_at);
  const end = new Date(slot.ends_at);
  const startDate = format.civilDate.format(start);
  const endDate = format.civilDate.format(end);
  const endDescription =
    startDate === endDate
      ? format.time.format(end)
      : `${endDate} às ${format.time.format(end)}`;
  return `${startDate} às ${format.time.format(start)} até ${endDescription} · ${slot.professional_name} · ${slot.service_name} · ${formatOfferingPrice(slot.price_cents)} · ${slot.duration_minutes} min`;
}

function isAgendaHistoryPage(
  value: unknown,
  appointmentId: string,
  offset: number,
): value is AgendaHistoryPage {
  return (
    isRecord(value) &&
    value.appointment_id === appointmentId &&
    isAgendaTimeZone(value.time_zone) &&
    value.limit === DEFAULT_PAGE_SIZE &&
    value.offset === offset &&
    typeof value.has_more === "boolean" &&
    Array.isArray(value.items) &&
    value.items.length <= DEFAULT_PAGE_SIZE &&
    value.items.every(isHistoryItem)
  );
}

function isHistoryItem(value: unknown): value is AgendaHistoryItem {
  if (
    !isRecord(value) ||
    typeof value.id !== "string" ||
    !isBookingInstant(value.changed_at) ||
    !isRecord(value.actor)
  )
    return false;
  const { source, role, professional_name: name } = value.actor;
  if (
    (source !== "client" && source !== "staff" && source !== "block") ||
    (source !== "client" && role !== "owner" && role !== "professional") ||
    (name !== undefined && typeof name !== "string")
  )
    return false;
  if (value.kind === "rescheduling")
    return isHistorySnapshot(value.before) && isHistorySnapshot(value.after);
  if (value.kind === "receipt_correction" || value.kind === "receipt_void") {
    const receipts =
      value.kind === "receipt_void"
        ? [value.receipt]
        : [value.before, value.after];
    return typeof value.reason === "string" && receipts.every(isAgendaReceipt);
  }
  return (
    value.kind === "state_change" &&
    typeof value.previous_state === "string" &&
    Object.hasOwn(agendaStates, value.previous_state) &&
    typeof value.new_state === "string" &&
    Object.hasOwn(agendaStates, value.new_state) &&
    (value.reason === undefined || typeof value.reason === "string")
  );
}

function isHistorySnapshot(value: unknown): value is AgendaHistorySnapshot {
  return (
    isRecord(value) &&
    typeof value.professional_name === "string" &&
    typeof value.service_name === "string" &&
    Number.isInteger(value.price_cents) &&
    Number.isInteger(value.duration_minutes) &&
    isBookingSlot(value)
  );
}
