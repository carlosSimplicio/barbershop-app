import { expect, test } from "vitest";

import { formatOfferingPrice } from "./money";

test.each([
  [-1, "R$\u00a0-0,01"],
  [-4001, "R$\u00a0-40,01"],
  [0, "R$\u00a00,00"],
  [4001, "R$\u00a040,01"],
])("formata %i centavos com o sinal e duas casas decimais", (cents, text) => {
  expect(formatOfferingPrice(cents)).toBe(text);
});
