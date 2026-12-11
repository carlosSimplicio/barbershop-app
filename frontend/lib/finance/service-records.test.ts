import { expect, test } from "vitest";

import {
  MAX_SERVICE_PERIOD_DAYS,
  servicePeriodMessages,
  validateServicePeriod,
} from "./service-records";

test("espelha as regras do período da API", () => {
  expect(
    validateServicePeriod({ start: "2027-01-01", end: "2027-01-01" }),
  ).toEqual({});
  expect(
    validateServicePeriod({ start: "2024-01-01", end: "2024-12-31" }),
  ).toEqual({});
  expect(MAX_SERVICE_PERIOD_DAYS).toBe(366);
  expect(
    validateServicePeriod({ start: "2025-01-01", end: "2026-01-02" }),
  ).toEqual({
    end: servicePeriodMessages.tooLong,
  });
  expect(
    validateServicePeriod({ start: "2027-01-02", end: "2027-01-01" }),
  ).toEqual({
    end: servicePeriodMessages.order,
  });
  expect(validateServicePeriod({ start: "", end: "2027-02-30" })).toEqual({
    start: servicePeriodMessages.startRequired,
    end: servicePeriodMessages.endRequired,
  });
});
