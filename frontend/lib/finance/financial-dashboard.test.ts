import { expect, test } from "vitest";

import {
  isFinancialDashboard,
  type DashboardQuery,
  type FinancialDashboard,
} from "./financial-dashboard";

const query: DashboardQuery = { serviceOffset: 0, expenseOffset: 0 };

function dashboard(recognizedAt: string, paidDate: string): FinancialDashboard {
  return {
    start_date: "2027-01-01",
    end_date: "2027-01-04",
    time_zone: "America/Sao_Paulo",
    summary: {
      completed_count: 1,
      revenue_cents: 2500,
      commission_cents: 500,
      average_ticket_cents: 2500,
    },
    service_records: {
      limit: 20,
      offset: 0,
      has_more: false,
      items: [
        {
          id: "5a00172f-c837-4163-8aaa-17abfca9b9c0",
          professional_id: "269b51ce-4749-432e-91c4-1033301942c0",
          professional_name: "Beatriz",
          service_id: "0b902963-f824-4ac4-9394-fab1104f77f0",
          service_name: "Corte",
          recognized_at: recognizedAt,
          charged_amount_cents: 2500,
          commission_amount_cents: 500,
          payment_method: "pix",
        },
      ],
    },
    expenses: {
      limit: 20,
      offset: 0,
      has_more: false,
      total_cents: 500,
      net_income_cents: 1500,
      items: [
        {
          id: "6cb2dcdc-75a7-4550-a134-59fdffc42a56",
          description: "Conta fictícia",
          category_name: "Água",
          paid_date: paidDate,
          amount_cents: 500,
        },
      ],
    },
  };
}

test.each([
  ["2027-01-01T03:00:00Z", "2027-01-01", true],
  ["2027-01-05T02:59:59Z", "2027-01-04", true],
  ["2027-01-01T02:59:59Z", "2027-01-01", false],
  ["2027-01-05T03:00:00Z", "2027-01-04", false],
  ["2027-01-01T03:00:00Z", "2026-12-31", false],
  ["2027-01-01T03:00:00Z", "2027-01-05", false],
])(
  "confere a data local do atendimento %s e a data civil da despesa %s",
  (recognizedAt, paidDate, expected) => {
    expect(isFinancialDashboard(dashboard(recognizedAt, paidDate), query)).toBe(
      expected,
    );
  },
);

test("mantém o ano com quatro dígitos ao validar a data de reconhecimento", () => {
  const past = {
    ...dashboard("0099-01-01T12:00:00Z", "0099-01-01"),
    start_date: "0099-01-01",
    end_date: "0099-01-01",
  };
  expect(isFinancialDashboard(past, query)).toBe(true);
});
