import { expect, test } from "vitest";
import {
  scheduleBlockTimeFormatter,
  scheduleBlockTimeOptions,
} from "./schedule-block-time";

test("preserva o fuso do estabelecimento e identifica minutos repetidos ou inexistentes", () => {
  const formatter = scheduleBlockTimeFormatter("America/New_York");
  expect(scheduleBlockTimeOptions("2030-01-10T12:00", formatter)).toEqual([
    "2030-01-10T12:00:00-05:00",
  ]);
  expect(scheduleBlockTimeOptions("2030-03-10T02:30", formatter)).toEqual([]);
  expect(scheduleBlockTimeOptions("2030-11-03T01:30", formatter)).toEqual([
    "2030-11-03T01:30:00-04:00",
    "2030-11-03T01:30:00-05:00",
  ]);
});
