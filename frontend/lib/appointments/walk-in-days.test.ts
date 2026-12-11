import { expect, test } from "vitest";

import { professionalWalkInDays } from "./walk-in-days";

test.each([
  ["2027-01-05", "2027-01-04", "04/01"],
  ["2027-03-01", "2027-02-28", "28/02"],
  ["2028-03-01", "2028-02-29", "29/02"],
  ["2027-01-01", "2026-12-31", "31/12"],
])("oferece %s e o dia civil anterior", (today, yesterday, label) => {
  const [day, month] = today.slice(5).split("-").reverse();
  expect(professionalWalkInDays(today)).toEqual([
    { date: today, label: `Hoje, ${day}/${month}` },
    { date: yesterday, label: `Ontem, ${label}` },
  ]);
});
