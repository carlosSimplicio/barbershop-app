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
export type ScheduleBlockImpactConfirmation =
  components["schemas"]["ScheduleBlockImpactConfirmation"];
export type ScheduleBlockImpact = { count: number; reference: string };
type BlocksQueryParameters = NonNullable<
  operations["getProfessionalScheduleBlocks"]["parameters"]["query"]
>;
export type ScheduleBlocksQuery = Required<
  Omit<BlocksQueryParameters, "cursor">
> &
  Pick<BlocksQueryParameters, "cursor">;

export function readScheduleBlockImpact(
  value: unknown,
): ScheduleBlockImpact | null {
  if (
    !value ||
    typeof value !== "object" ||
    !("code" in value) ||
    value.code !== "appointment_impact" ||
    !("affected_count" in value) ||
    typeof value.affected_count !== "number" ||
    !Number.isSafeInteger(value.affected_count) ||
    value.affected_count < 1 ||
    !("impact_reference" in value) ||
    typeof value.impact_reference !== "string" ||
    !value.impact_reference.trim()
  )
    return null;
  return { count: value.affected_count, reference: value.impact_reference };
}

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
