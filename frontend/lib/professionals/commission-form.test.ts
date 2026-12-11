import { expect, test } from "vitest";
import { parseCommissionDraft, toCommissionDraft } from "./commission-form";

test("preserva o último centavo representável e recusa o valor seguinte", () => {
  const rule = {
    type: "fixed",
    amount_cents: Number.MAX_SAFE_INTEGER,
  } as const;
  const draft = toCommissionDraft(rule);
  expect(draft.value).toBe("90071992547409,91");
  expect(parseCommissionDraft(draft)).toEqual(rule);
  expect(
    parseCommissionDraft({ type: "fixed", value: "90071992547409,92" }),
  ).toBeNull();
});

test("recusa percentuais vazios, negativos, acima de 100% ou com casas a mais", () => {
  for (const value of ["", "-0,01", "100,01", "12,345"]) {
    expect(parseCommissionDraft({ type: "percentage", value })).toBeNull();
  }
  expect(parseCommissionDraft({ type: "percentage", value: "100,00" })).toEqual(
    {
      type: "percentage",
      rate_basis_points: 10_000,
    },
  );
});
