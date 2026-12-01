import type {
  EditScheduleBlock,
  ScheduleBlock,
  ScheduleBlocksPage,
  ScheduleBlocksQuery,
} from "./schedule-blocks-api";

export type ScheduleBlockValues = {
  starts_at: string;
  ends_at: string;
  reason: string | null;
};

export const MAX_BLOCK_REASON_CODE_POINTS = 250;

const blockStatuses = {
  upcoming: "Futuro",
  ongoing: "Em andamento",
  ended: "Encerrado",
  cancelled: "Cancelado",
} satisfies Record<ScheduleBlock["status"], string>;

const uuid = /^[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}$/i;
const timestamp = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,6})?Z$/;

export function isScheduleBlockTimestamp(value: unknown): value is string {
  return (
    typeof value === "string" &&
    timestamp.test(value) &&
    Number.isFinite(Date.parse(value))
  );
}

export function blockStatusLabel(block: ScheduleBlock) {
  return blockStatuses[block.status];
}

export function isHistoryBlock(block: ScheduleBlock) {
  return block.status === "ended" || block.status === "cancelled";
}

export function blockChanges(
  original: ScheduleBlock,
  values: ScheduleBlockValues,
): EditScheduleBlock {
  const changes: EditScheduleBlock = {};
  if (Date.parse(values.starts_at) !== Date.parse(original.starts_at))
    changes.starts_at = values.starts_at;
  if (Date.parse(values.ends_at) !== Date.parse(original.ends_at))
    changes.ends_at = values.ends_at;
  if (values.reason !== (original.reason ?? null))
    changes.reason = values.reason;
  return changes;
}

export function blockFormatter(timeZone: string) {
  return new Intl.DateTimeFormat("pt-BR", {
    timeZone,
    day: "2-digit",
    month: "2-digit",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZoneName: "longOffset",
  });
}

export function formatBlockInterval(
  block: ScheduleBlock,
  formatter: Intl.DateTimeFormat,
) {
  return `${formatter.format(Date.parse(block.starts_at))} – ${formatter.format(Date.parse(block.ends_at))}`;
}

export function isScheduleBlock(value: unknown): value is ScheduleBlock {
  if (typeof value !== "object" || value === null) return false;
  const record = value as Record<string, unknown>;
  if (
    typeof record.id !== "string" ||
    !uuid.test(record.id) ||
    !isScheduleBlockTimestamp(record.starts_at) ||
    !isScheduleBlockTimestamp(record.ends_at) ||
    typeof record.status !== "string" ||
    !Object.hasOwn(blockStatuses, record.status)
  )
    return false;

  const start = Date.parse(record.starts_at);
  const end = Date.parse(record.ends_at);
  return (
    start < end &&
    (record.reason === undefined ||
      (typeof record.reason === "string" &&
        [...record.reason].length <= MAX_BLOCK_REASON_CODE_POINTS))
  );
}

export function parseBlocksPage(
  value: unknown,
  professionalId: string,
  query: ScheduleBlocksQuery,
): ScheduleBlocksPage | null {
  if (typeof value !== "object" || value === null) return null;
  const page = value as Record<string, unknown>;
  if (
    page.professional_id !== professionalId ||
    typeof page.time_zone !== "string" ||
    !page.time_zone ||
    typeof page.can_write !== "boolean" ||
    typeof page.has_more !== "boolean" ||
    (page.next_cursor !== undefined &&
      (!page.has_more ||
        typeof page.next_cursor !== "string" ||
        !/^[A-Za-z0-9_-]{1,128}$/.test(page.next_cursor))) ||
    page.limit !== query.limit ||
    page.offset !== query.offset ||
    !Array.isArray(page.items) ||
    page.items.length > query.limit ||
    !page.items.every(
      (block: unknown) =>
        isScheduleBlock(block) &&
        isHistoryBlock(block) === (query.view === "history"),
    )
  )
    return null;
  try {
    blockFormatter(page.time_zone);
  } catch {
    return null;
  }
  return page as ScheduleBlocksPage;
}
