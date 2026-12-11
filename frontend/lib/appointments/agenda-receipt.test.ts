import { expect, test } from "vitest";

import {
  parseReceiptDraft,
  receiptRequest,
  toReceiptDraft,
} from "./agenda-receipt";

test.each([
  ["12", 1200],
  ["12,5", 1250],
  ["0,01", 1],
  ["99999,99", 9_999_999],
])("interpreta o valor %s", (amount, cents) => {
  expect(parseReceiptDraft({ amount, payment: "pix" })).toEqual({
    charged_amount_cents: cents,
    payment_method: "pix",
  });
});

test.each(["", "-1", "1,234", "1.000,00", "100000", "abc"])(
  "recusa o valor %s",
  (amount) => {
    expect(parseReceiptDraft({ amount, payment: "pix" })).toBeUndefined();
  },
);

test("exige pagamento somente para valor positivo e não o envia em atendimento gratuito", () => {
  expect(parseReceiptDraft({ amount: "10" })).toBeUndefined();
  expect(parseReceiptDraft({ amount: "0", payment: "cash" })).toEqual({
    charged_amount_cents: 0,
  });
});

test("envia o valor somente quando difere do preço da reserva", () => {
  const receipt = parseReceiptDraft(toReceiptDraft(1205, "card"));
  expect(receipt && receiptRequest(receipt, 1205)).toEqual({
    payment_method: "card",
  });
  expect(receipt && receiptRequest(receipt, 1200)).toEqual({
    charged_amount_cents: 1205,
    payment_method: "card",
  });
});
