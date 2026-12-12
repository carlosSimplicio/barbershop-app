import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { AuthProvider } from "@/components/session/auth-provider/auth-provider";
import { configureApiSessionObserver } from "@/lib/api/client";
import type { AuthPrincipal } from "@/lib/auth/session-api/session-api";
import type { components } from "@/types/generated/api";

import FinancialDashboardPage from "./page";

type Dashboard = components["schemas"]["FinancialDashboardResponse"];

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));

function session(role: AuthPrincipal["role"] = "owner") {
  return Response.json({
    user_id: "4bb49346-9b95-419c-a7bd-4a2e2a8728ef",
    establishment_id: "076bbdc4-ab97-4e38-8fd6-5af7b0d52daf",
    email: "owner@example.test",
    role,
    password_change_required: false,
  } satisfies AuthPrincipal);
}

function dashboard(changes: Partial<Dashboard> = {}): Dashboard {
  return {
    start_date: "2027-01-01",
    end_date: "2027-01-04",
    time_zone: "America/Sao_Paulo",
    summary: {
      completed_count: 0,
      revenue_cents: 0,
      commission_cents: 0,
      average_ticket_cents: 0,
    },
    service_records: { items: [], limit: 20, offset: 0, has_more: false },
    expenses: {
      items: [],
      limit: 20,
      offset: 0,
      has_more: false,
      total_cents: 0,
      net_income_cents: 0,
    },
    ...changes,
  };
}

function mockFetch(...pages: (Dashboard | Response)[]) {
  const fetch = vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(session());
  for (const page of pages)
    fetch.mockResolvedValueOnce(
      page instanceof Response ? page : Response.json(page),
    );
  return fetch;
}

function renderPage() {
  render(
    <AuthProvider>
      <FinancialDashboardPage />
    </AuthProvider>,
  );
}

function query(input: unknown) {
  const url = new URL(String(input), "https://example.test");
  expect(url.pathname).toBe("/api/v1/financial-dashboard");
  return Object.fromEntries(url.searchParams);
}

const december = { start_date: "2026-12-01", end_date: "2026-12-31" };

function draftPeriod(period: Pick<Dashboard, "start_date" | "end_date">) {
  fireEvent.change(screen.getByLabelText("Data inicial"), {
    target: { value: period.start_date },
  });
  fireEvent.change(screen.getByLabelText("Data final"), {
    target: { value: period.end_date },
  });
}

afterEach(() => {
  configureApiSessionObserver(null);
  replace.mockReset();
  vi.restoreAllMocks();
});

test("abre a visão geral com o período retornado e mostra os indicadores", async () => {
  const fetch = mockFetch(dashboard());
  renderPage();
  expect(
    await screen.findByText("Período consultado: 01/01/2027 a 04/01/2027"),
  ).toBeVisible();
  expect(query(fetch.mock.calls[1][0])).toEqual({
    limit: "20",
    offset: "0",
    expense_limit: "20",
    expense_offset: "0",
  });
  expect(screen.getByRole("link", { name: "Financeiro" })).toHaveAttribute(
    "aria-current",
    "page",
  );
  expect(screen.getByLabelText("Data inicial")).toHaveValue("2027-01-01");
  expect(screen.getByText("Resultado líquido")).toBeVisible();
  expect(
    screen.getByText("Nenhum lançamento financeiro neste período."),
  ).toBeVisible();
});

test("aplica só datas válidas e mantém o período consultado nas novas tentativas", async () => {
  const empty = dashboard(december);
  const expense = {
    id: "6cb2dcdc-75a7-4550-a134-59fdffc42a56",
    description: "Conta fictícia",
    category_name: "Aluguel",
    paid_date: "2026-12-30",
    amount_cents: 4001,
  };
  const fetch = mockFetch(dashboard(), new Response(null, { status: 503 }), {
    ...empty,
    expenses: {
      ...empty.expenses!,
      items: [expense],
      total_cents: 4001,
      net_income_cents: -4001,
    },
  });
  renderPage();
  await screen.findByText("Resultado líquido");
  fireEvent.change(screen.getByLabelText("Data final"), {
    target: { value: "2026-12-31" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  expect(
    screen.getByText("Informe uma data final igual ou posterior à inicial."),
  ).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(2);
  draftPeriod(december);
  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  await screen.findByRole("alert", {
    name: "Não foi possível consultar o financeiro",
  });
  draftPeriod({ start_date: "2026-11-01", end_date: "2026-11-30" });
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  const period = await screen.findByText(
    "Período consultado: 01/12/2026 a 31/12/2026",
  );
  expect(period).toBeVisible();
  expect(screen.getByText(/R\$\s*-40,01/)).toBeVisible();
  expect(query(fetch.mock.calls[3][0])).toMatchObject(december);
});

test("ignora uma resposta antiga após consultar outro período", async () => {
  let resolveOld: (response: Response) => void = () => {};
  const fetch = mockFetch(dashboard())
    .mockImplementationOnce(
      () => new Promise<Response>((resolve) => (resolveOld = resolve)),
    )
    .mockResolvedValueOnce(
      Response.json(
        dashboard({ start_date: "2026-11-01", end_date: "2026-11-30" }),
      ),
    );
  renderPage();
  await screen.findByText("Resultado líquido");
  draftPeriod(december);
  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  draftPeriod({ start_date: "2026-11-01", end_date: "2026-11-30" });
  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  expect(
    await screen.findByText("Período consultado: 01/11/2026 a 30/11/2026"),
  ).toBeVisible();
  expect((fetch.mock.calls[2][1] as RequestInit).signal?.aborted).toBe(true);
  await act(async () => resolveOld(Response.json(dashboard(december))));
  expect(
    screen.queryByText("Período consultado: 01/12/2026 a 31/12/2026"),
  ).toBeNull();
});

test("recusa resposta fora do contrato e retira dados após 401", async () => {
  mockFetch(
    Response.json({ ...dashboard(), expenses: null }),
    dashboard(),
    Response.json(
      { code: "authentication_required", message: "Entre novamente." },
      { status: 401 },
    ),
  );
  renderPage();
  await screen.findByRole("alert", {
    name: "Não foi possível consultar o financeiro",
  });
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  await screen.findByText("Resultado líquido");
  fireEvent.click(screen.getByRole("button", { name: "Atualizar" }));
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/login"));
  expect(screen.queryByText("Resultado líquido")).toBeNull();
});

test("encaminha o profissional sem consultar o financeiro geral", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"));
  renderPage();
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/testes"));
  expect(fetch).toHaveBeenCalledTimes(1);
});
