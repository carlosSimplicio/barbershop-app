import { render, screen } from "@testing-library/react";
import { vi } from "vitest";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import type {
  Expense,
  ExpenseCategory,
  ExpensesPage,
} from "@/lib/finance/expenses";

import { ExpensesWorkspace } from "./expenses-workspace";

export const rent: ExpenseCategory = {
  id: "rent",
  kind: "default",
  name: "Aluguel",
  active: true,
};
export const uniforms: ExpenseCategory = {
  id: "29a8a3f1-8d6c-4c1e-9d66-5a8e4b7f2c10",
  kind: "custom",
  name: "Uniformes",
  active: true,
};
export const oldCategory: ExpenseCategory = {
  id: "d9c1f1f4-5d9a-4f0e-8a51-0f4c2e7b9a33",
  kind: "custom",
  name: "Antiga",
  active: false,
};

export const plannedExpense: Expense = {
  id: "8a7f2d8e-63f4-4b5f-9a0c-1d9b5c0f3e21",
  version: "0",
  description: "Aluguel fictício",
  category: rent,
  amount_cents: 150000,
  planned_date: "2027-01-05",
  status: "planned",
  overdue: false,
};

export const paidExpense: Expense = {
  ...plannedExpense,
  version: "1",
  status: "paid",
  paid_date: "2027-01-04",
};

export const canceledExpense: Expense = {
  ...plannedExpense,
  version: "1",
  status: "canceled",
  canceled_at: "2027-01-04T15:00:00Z",
  cancellation_reason: "Lançada por engano",
};

export function expensesPage(
  status: Expense["status"],
  changes: Partial<ExpensesPage> = {},
): ExpensesPage {
  return {
    status,
    expenses: [
      {
        planned: plannedExpense,
        paid: paidExpense,
        canceled: canceledExpense,
      }[status],
    ],
    today: "2027-01-04",
    time_zone: "America/Sao_Paulo",
    ...(status === "paid"
      ? { start_date: "2027-01-01", end_date: "2027-01-04" }
      : {}),
    can_write: true,
    limit: 20,
    offset: 0,
    has_more: false,
    ...changes,
  };
}

export function refusal(
  status: number,
  code: string,
  field?: { field: string; code: string; message: string },
) {
  return Response.json(
    {
      code,
      message: "Mensagem da API.",
      request_id: "test",
      ...(field ? { fields: [field] } : {}),
    },
    { status },
  );
}

type Answer = (body: unknown, url: URL) => Response | Promise<Response>;

/** Answers by method and path, and keeps the calls in order. An unexpected request fails. */
export function fakeExpensesApi(answers: Record<string, Answer>) {
  const calls: { route: string; body: unknown; query: URLSearchParams }[] = [];
  const all: Record<string, Answer> = {
    "GET /api/v1/expenses": (_, url) =>
      Response.json(
        expensesPage(url.searchParams.get("status") as Expense["status"]),
      ),
    ...answers,
  };
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = new URL(String(input), "https://example.test");
    const route = `${init?.method ?? "GET"} ${url.pathname}`;
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ route, body, query: url.searchParams });
    const answer = all[route];
    if (!answer) throw new Error(`unexpected request: ${route}`);
    return answer(body, url);
  });
  return {
    to: (route: string) => calls.filter((call) => call.route === route),
    set: (route: string, answer: Answer) => {
      all[route] = answer;
    },
  };
}

export async function renderExpenses() {
  render(<ExpensesWorkspace />);
  await screen.findByRole("list", { name: "Despesas previstas" });
}

/** Requires the test file to mock the auth provider. */
export function signInOwner() {
  vi.mocked(useAuthSession).mockReturnValue({
    reload: vi.fn(),
    state: {
      status: "authenticated",
      principal: {
        user_id: "owner",
        establishment_id: "shop",
        role: "owner",
        password_change_required: false,
        email: "owner@example.test",
      },
    },
  } as unknown as ReturnType<typeof useAuthSession>);
}
