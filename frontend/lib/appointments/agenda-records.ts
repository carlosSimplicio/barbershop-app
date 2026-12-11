import type { AgendaAppointment, AgendaPage, AgendaWalkIn } from "./agenda-api";

export type AgendaRecord =
  | { kind: "appointment"; item: AgendaAppointment }
  | { kind: "walk-in"; item: AgendaWalkIn };

export function agendaRecordInstant(record: AgendaRecord) {
  return record.kind === "appointment"
    ? record.item.starts_at
    : record.item.occurred_at;
}

/** Rebuilds the single order that the API uses to paginate both lists. */
export function agendaRecords(page: AgendaPage): AgendaRecord[] {
  const records: AgendaRecord[] = [
    ...page.appointments.map((item) => ({
      kind: "appointment" as const,
      item,
    })),
    ...(page.walk_ins ?? []).map((item) => ({
      kind: "walk-in" as const,
      item,
    })),
  ];
  return records.sort(
    (left, right) =>
      Date.parse(agendaRecordInstant(left)) -
        Date.parse(agendaRecordInstant(right)) ||
      left.item.id.localeCompare(right.item.id),
  );
}

/** Adds, moves or, when it left the page, removes one record, respecting the page limit. */
export function placeAgendaRecord(
  page: AgendaPage,
  record: AgendaRecord,
  belongsToPage = true,
): AgendaPage {
  const records = agendaRecords(page).filter(
    ({ item }) => item.id !== record.item.id,
  );
  const placed = withRecords(
    page,
    belongsToPage ? [...records, record] : records,
  );
  const ordered = agendaRecords(placed);
  return {
    ...withRecords(page, ordered.slice(0, page.limit)),
    has_more: page.has_more || ordered.length > page.limit,
  };
}

function withRecords(page: AgendaPage, records: AgendaRecord[]): AgendaPage {
  return {
    ...page,
    appointments: records.flatMap((record) =>
      record.kind === "appointment" ? [record.item] : [],
    ),
    walk_ins:
      page.walk_ins &&
      records.flatMap((record) =>
        record.kind === "walk-in" ? [record.item] : [],
      ),
  };
}
