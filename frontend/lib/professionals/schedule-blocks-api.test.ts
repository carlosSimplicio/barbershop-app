import { expect, test } from "vitest";

import { readScheduleBlockImpact } from "./schedule-blocks-api";

const conflict = (affected_count: number) => ({
  code: "appointment_impact",
  message: "Erro fictício",
  request_id: "test",
  affected_count,
  impact_reference: "a".repeat(64),
});

test("asks for a decision only when appointments are affected", () => {
  expect(readScheduleBlockImpact(conflict(2))).toEqual({
    count: 2,
    reference: "a".repeat(64),
  });
  expect(readScheduleBlockImpact(conflict(0))).toBeNull();
});
