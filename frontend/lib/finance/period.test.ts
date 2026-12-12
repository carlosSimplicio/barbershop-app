import { expect, test } from "vitest";

import { MAX_PERIOD_DAYS, periodMessages, validatePeriod } from "./period";

test("espelha as regras do período da API", () => {
  expect(validatePeriod({ start: "2027-01-01", end: "2027-01-01" })).toEqual(
    {},
  );
  expect(validatePeriod({ start: "2024-01-01", end: "2024-12-31" })).toEqual(
    {},
  );
  expect(MAX_PERIOD_DAYS).toBe(366);
  expect(validatePeriod({ start: "2025-01-01", end: "2026-01-02" })).toEqual({
    end: periodMessages.tooLong,
  });
  expect(validatePeriod({ start: "2027-01-02", end: "2027-01-01" })).toEqual({
    end: periodMessages.order,
  });
  expect(validatePeriod({ start: "", end: "2027-02-30" })).toEqual({
    start: periodMessages.startRequired,
    end: periodMessages.endRequired,
  });
});
