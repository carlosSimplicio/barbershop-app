import { apiFetch } from "@/lib/api/client";
import type { components, operations } from "@/types/generated/api";

export type ScheduleBlock = components["schemas"]["ProfessionalScheduleBlock"];
export type ScheduleBlocksPage =
  components["schemas"]["ProfessionalScheduleBlocksResponse"];
export type CreateScheduleBlock =
  components["schemas"]["CreateProfessionalScheduleBlockRequest"];
export type CreatedScheduleBlock =
  components["schemas"]["CreateProfessionalScheduleBlockResponse"];
export type EditScheduleBlock =
  components["schemas"]["EditProfessionalScheduleBlockRequest"];
type BlocksQueryParameters = NonNullable<
  operations["getProfessionalScheduleBlocks"]["parameters"]["query"]
>;
export type ScheduleBlocksQuery = Required<
  Omit<BlocksQueryParameters, "cursor">
> &
  Pick<BlocksQueryParameters, "cursor">;

function scheduleBlocksPath(professionalId: string): `/api/v1/${string}` {
  return `/api/v1/professionals/${encodeURIComponent(professionalId)}/schedule-blocks`;
}

function scheduleBlockPath(
  professionalId: string,
  blockId: string,
): `/api/v1/${string}` {
  return `${scheduleBlocksPath(professionalId)}/${encodeURIComponent(blockId)}`;
}

export function listScheduleBlocks(
  professionalId: string,
  { view, limit, offset, cursor }: ScheduleBlocksQuery,
  signal?: AbortSignal,
) {
  const query = new URLSearchParams({
    view,
    limit: String(limit),
    offset: String(offset),
  });
  if (cursor !== undefined) query.set("cursor", cursor);
  return apiFetch<ScheduleBlocksPage>(
    `${scheduleBlocksPath(professionalId)}?${query}`,
    { signal },
  );
}

export function createScheduleBlock(
  professionalId: string,
  input: CreateScheduleBlock,
  signal: AbortSignal,
) {
  return apiFetch<CreatedScheduleBlock>(scheduleBlocksPath(professionalId), {
    method: "POST",
    csrf: true,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
    signal,
  });
}

export function editScheduleBlock(
  professionalId: string,
  blockId: string,
  input: EditScheduleBlock,
  signal: AbortSignal,
) {
  return apiFetch<ScheduleBlock>(scheduleBlockPath(professionalId, blockId), {
    method: "PATCH",
    csrf: true,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
    signal,
  });
}

export function cancelScheduleBlock(
  professionalId: string,
  blockId: string,
  signal: AbortSignal,
) {
  return apiFetch<ScheduleBlock>(
    `${scheduleBlockPath(professionalId, blockId)}/cancellation`,
    {
      method: "POST",
      csrf: true,
      signal,
    },
  );
}
