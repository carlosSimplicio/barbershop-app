import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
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

function session(
  role: AuthPrincipal["role"] = "owner",
  passwordChangeRequired = false,
) {
  return Response.json({
    user_id: "4bb49346-9b95-419c-a7bd-4a2e2a8728ef",
    establishment_id: "076bbdc4-ab97-4e38-8fd6-5af7b0d52daf",
    email: "owner@example.test",
    role,
    password_change_required: passwordChangeRequired,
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

function catalogPage(url: URL, items: unknown[] = [], hasMore = false) {
  return Response.json({
    items,
    has_more: hasMore,
    can_write: false,
    limit: Number(url.searchParams.get("limit")),
    offset: Number(url.searchParams.get("offset")),
  });
}

function installFetch(fetch: typeof globalThis.fetch, catalog = catalogPage) {
  vi.spyOn(globalThis, "fetch").mockImplementation((input, options) => {
    const url = new URL(String(input), "https://example.test");
    if (
      url.pathname === "/api/v1/professionals" ||
      url.pathname === "/api/v1/services"
    ) {
      return Promise.resolve(catalog(url));
    }
    return fetch(input, options);
  });
}

function mockFetch(...pages: (Dashboard | Response)[]) {
  const fetch = vi
    .fn<typeof globalThis.fetch>()
    .mockResolvedValueOnce(session());
  for (const page of pages)
    fetch.mockResolvedValueOnce(
      page instanceof Response ? page : Response.json(page),
    );
  installFetch(fetch);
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
  expect(
    screen
      .getByRole("heading", { level: 1, name: "Financeiro" })
      .closest("header"),
  ).toContainElement(screen.getByRole("button", { name: "Atualizar" }));
  expect(screen.getByText("Painel do estabelecimento")).toBeVisible();
  expect(screen.getByLabelText("Data inicial")).toHaveValue("2027-01-01");
  expect(screen.getByText("Resultado líquido")).toBeVisible();
  expect(screen.getByText("Nenhuma despesa paga neste período.")).toBeVisible();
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
  expect(screen.getByText(/-R\$\s*40,01/)).toBeVisible();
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

test("encaminha para a troca de senha quando ela passa a ser exigida", async () => {
  const fetch = mockFetch(
    dashboard(),
    Response.json(
      {
        code: "password_change_required",
        request_id: "test",
        message: "Defina uma nova senha para continuar.",
      },
      { status: 403 },
    ),
    session("owner", true),
  );
  renderPage();
  await screen.findByText("Resultado líquido");
  fireEvent.click(screen.getByRole("button", { name: "Atualizar" }));
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/testes"));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(4));
  expect(String(fetch.mock.calls[3][0])).toContain("/api/v1/auth/me");
  expect(screen.queryByText("Resultado líquido")).toBeNull();
  expect(
    screen.queryByText("Não foi possível consultar o financeiro"),
  ).toBeNull();
});

test("encaminha o profissional sem consultar o financeiro geral", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"));
  renderPage();
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/testes"));
  expect(fetch).toHaveBeenCalledTimes(1);
});

test("detalha pagos e gratuitos no fuso retornado e pagina somente os atendimentos", async () => {
  const record = {
    id: "5a00172f-c837-4163-8aaa-17abfca9b9c0",
    professional_id: "269b51ce-4749-432e-91c4-1033301942c0",
    professional_name: "Beatriz",
    service_id: "0b902963-f824-4ac4-9394-fab1104f77f0",
    service_name: "Corte",
    recognized_at: "2027-01-04T01:30:00Z",
    charged_amount_cents: 1200,
    commission_amount_cents: 100,
    payment_method: "pix",
  } as const;
  const free = {
    ...record,
    payment_method: undefined,
    id: "0138fed7-ca55-4590-b9bb-36c2861aa700",
    service_name: "Ajuste",
    charged_amount_cents: 0,
    commission_amount_cents: 0,
  };
  const first = dashboard({
    summary: {
      completed_count: 21,
      revenue_cents: 22800,
      commission_cents: 1900,
      average_ticket_cents: 1086,
    },
    service_records: {
      items: [
        record,
        free,
        ...Array.from({ length: 18 }, (_, index) => ({
          ...record,
          id: `eb6536e4-a63c-460d-9c8b-${String(index).padStart(12, "0")}`,
        })),
      ],
      limit: 20,
      offset: 0,
      has_more: true,
    },
  });
  const fetch = mockFetch(first, {
    ...first,
    service_records: {
      items: [{ ...free, service_name: "Retoque" }],
      limit: 20,
      offset: 20,
      has_more: false,
    },
  });
  renderPage();
  const table = await screen.findByRole("table", {
    name: "Atendimentos do período",
  });
  const rows = within(table).getAllByRole("row");
  expect(rows[1]).toHaveTextContent("03/01/2027");
  expect(rows[1]).toHaveTextContent(/Beatriz.*Corte.*Pix.*R\$ 12,00.*R\$ 1,00/);
  expect(rows[2]).toHaveTextContent(/Ajuste.*Gratuito.*R\$ 0,00/);

  draftPeriod(december);
  const pagination = screen.getByRole("navigation", {
    name: "Paginação dos atendimentos",
  });
  const next = within(pagination).getByRole("button", { name: "Próxima" });
  next.focus();
  fireEvent.click(next);
  expect(await screen.findByText("Retoque")).toBeVisible();
  expect(pagination).toHaveFocus();
  expect(screen.getByText("Página 2")).toBeVisible();
  expect(screen.getByText(/R\$\s*228,00/)).toBeVisible();
  expect(query(fetch.mock.calls[2][0])).toEqual({
    start_date: "2027-01-01",
    end_date: "2027-01-04",
    limit: "20",
    offset: "20",
    expense_limit: "20",
    expense_offset: "0",
  });
});

test("mantém o resultado ocupado ao atualizar e o descarta após uma falha", async () => {
  let resolveRefresh: (reply: Response) => void = () => {};
  mockFetch(dashboard())
    .mockImplementationOnce(
      () => new Promise<Response>((resolve) => (resolveRefresh = resolve)),
    )
    .mockResolvedValueOnce(new Response(null, { status: 503 }))
    .mockResolvedValueOnce(Response.json(dashboard()));
  renderPage();
  const metrics = await screen.findByLabelText("Indicadores do período");
  expect(metrics).toHaveAttribute("aria-busy", "false");
  const refresh = screen.getByRole("button", { name: "Atualizar" });
  refresh.focus();
  fireEvent.click(refresh);
  expect(refresh).toBeEnabled();
  expect(refresh).toHaveFocus();
  expect(metrics).toBeVisible();
  expect(metrics).toHaveAttribute("aria-busy", "true");
  await act(async () => resolveRefresh(Response.json(dashboard())));
  expect(metrics).toHaveAttribute("aria-busy", "false");
  fireEvent.click(refresh);
  const retry = await screen.findByRole("button", { name: "Tentar novamente" });
  expect(screen.queryByLabelText("Indicadores do período")).toBeNull();
  retry.focus();
  fireEvent.click(retry);
  expect(refresh).toHaveFocus();
  expect(await screen.findByLabelText("Indicadores do período")).toBeVisible();
  expect(refresh).toHaveFocus();
});

test("informa quando o período não tem atendimentos válidos", async () => {
  mockFetch(dashboard());
  renderPage();
  expect(
    await screen.findByText("Nenhum atendimento válido neste período."),
  ).toBeVisible();
});

test("pagina despesas por data de pagamento, preservando a página dos atendimentos e os totais", async () => {
  const payment = {
    id: "6cb2dcdc-75a7-4550-a134-59fdffc42a56",
    description: "Aluguel fictício",
    category_name: "Aluguel",
    amount_cents: 150000,
    paid_date: "2027-01-04",
  };
  const fullPage = Array.from({ length: 20 }, (_, index) => ({
    ...payment,
    id: `eb6536e4-a63c-460d-9c8b-${String(index).padStart(12, "0")}`,
    description: index === 0 ? payment.description : `Despesa ${index}`,
  }));
  const record: Dashboard["service_records"]["items"][number] = {
    id: "5a00172f-c837-4163-8aaa-17abfca9b9c0",
    professional_id: "269b51ce-4749-432e-91c4-1033301942c0",
    professional_name: "Beatriz",
    service_id: "0b902963-f824-4ac4-9394-fab1104f77f0",
    service_name: "Corte",
    recognized_at: "2027-01-04T01:30:00Z",
    charged_amount_cents: 1000,
    commission_amount_cents: 100,
    payment_method: "cash",
  };
  const expenses = {
    items: fullPage,
    limit: 20,
    offset: 0,
    has_more: true,
    total_cents: 9009000,
    net_income_cents: -8990100,
  };
  const initial = dashboard({
    summary: {
      completed_count: 21,
      revenue_cents: 21000,
      commission_cents: 2100,
      average_ticket_cents: 1000,
    },
    service_records: {
      items: Array.from({ length: 20 }, (_, index) => ({
        ...record,
        id: `d01a4070-8614-4788-90f6-${String(index).padStart(12, "0")}`,
      })),
      limit: 20,
      offset: 0,
      has_more: true,
    },
    expenses,
  });
  const laterServices = {
    ...initial,
    service_records: {
      items: [record],
      limit: 20,
      offset: 20,
      has_more: false,
    },
  };
  const lastExpense = {
    ...payment,
    description: "Água fictícia",
    category_name: "Água",
    amount_cents: 9000,
    paid_date: "2027-01-03",
  };
  const laterExpenses = {
    ...laterServices,
    expenses: { ...expenses, offset: 20 },
  };
  const reducedExpenses = {
    ...expenses,
    total_cents: 3009000,
    net_income_cents: -2990100,
  };
  let resolveExpenses: (result: Response) => void = () => {};
  const fetch = mockFetch(initial, laterServices)
    .mockImplementationOnce(
      () => new Promise<Response>((resolve) => (resolveExpenses = resolve)),
    )
    .mockResolvedValueOnce(
      Response.json({
        ...laterServices,
        expenses: { ...expenses, offset: 40 },
      }),
    )
    .mockResolvedValueOnce(
      Response.json({
        ...laterServices,
        expenses: {
          ...expenses,
          items: [lastExpense],
          offset: 60,
          has_more: false,
        },
      }),
    )
    .mockResolvedValueOnce(
      Response.json({
        ...laterServices,
        expenses: {
          ...reducedExpenses,
          items: [],
          offset: 60,
          has_more: false,
        },
      }),
    )
    .mockResolvedValueOnce(
      Response.json({ ...laterServices, expenses: reducedExpenses }),
    )
    .mockResolvedValueOnce(new Response(null, { status: 503 }));
  renderPage();
  const table = await screen.findByRole("table", {
    name: "Despesas pagas do período",
  });
  expect(within(table).getAllByRole("row")[1]).toHaveTextContent(
    /Aluguel fictício.*Aluguel.*04\/01\/2027.*R\$\s*1\.500,00/,
  );
  const servicePagination = screen.getByRole("navigation", {
    name: "Paginação dos atendimentos",
  });
  const expensePagination = screen.getByRole("navigation", {
    name: "Paginação das despesas",
  });
  fireEvent.click(
    within(servicePagination).getByRole("button", { name: "Próxima" }),
  );
  await within(servicePagination).findByText("Página 2");
  const nextExpense = within(expensePagination).getByRole("button", {
    name: "Próxima",
  });
  nextExpense.focus();
  fireEvent.click(nextExpense);
  expect(expensePagination).toHaveFocus();
  expect(nextExpense).toBeDisabled();
  expect(screen.getByText("Carregando financeiro…")).toBeVisible();
  await act(async () => resolveExpenses(Response.json(laterExpenses)));
  expect(within(expensePagination).getByText("Página 2")).toBeVisible();
  expect(expensePagination).toHaveFocus();
  fireEvent.click(nextExpense);
  await within(expensePagination).findByText("Página 3");
  fireEvent.click(nextExpense);
  expect(await screen.findByText("Água fictícia")).toBeVisible();
  expect(screen.getByText(/R\$\s*90\.090,00/)).toBeVisible();
  expect(query(fetch.mock.calls[5][0])).toMatchObject({
    start_date: initial.start_date,
    end_date: initial.end_date,
    offset: "20",
    expense_offset: "60",
  });
  fireEvent.click(screen.getByRole("button", { name: "Atualizar" }));
  expect(await screen.findByText("Aluguel fictício")).toBeVisible();
  expect(fetch.mock.calls.slice(6).map(([input]) => query(input))).toEqual([
    expect.objectContaining({ offset: "20", expense_offset: "60" }),
    expect.objectContaining({ offset: "20", expense_offset: "0" }),
  ]);
  fireEvent.click(
    within(
      screen.getByRole("navigation", { name: "Paginação das despesas" }),
    ).getByRole("button", { name: "Próxima" }),
  );
  expect(
    await screen.findByRole("button", { name: "Tentar novamente" }),
  ).toHaveFocus();
});

test("combina filtros, inclui opções inativas de outras páginas e volta à visão geral", async () => {
  const professional = {
    id: "269b51ce-4749-432e-91c4-1033301942c0",
    name: "Beatriz",
    active: false,
  };
  const service = {
    id: "0b902963-f824-4ac4-9394-fab1104f77f0",
    name: "Corte",
    active: false,
  };
  const filtered = { ...dashboard(december), expenses: undefined };
  const fetch = vi
    .fn<typeof globalThis.fetch>()
    .mockResolvedValueOnce(session())
    .mockResolvedValueOnce(Response.json(dashboard()))
    .mockResolvedValueOnce(Response.json(filtered))
    .mockResolvedValueOnce(Response.json(filtered))
    .mockResolvedValueOnce(Response.json(dashboard(december)));
  const catalogs = vi.fn((url: URL) => {
    if (url.pathname.endsWith("/services")) return catalogPage(url, [service]);
    if (url.searchParams.get("offset") === "20")
      return catalogPage(url, [professional]);
    return catalogPage(
      url,
      Array.from({ length: 20 }, (_, index) => ({
        ...professional,
        id: `eb6536e4-a63c-460d-9c8b-${String(index).padStart(12, "0")}`,
        name: `Profissional ${index}`,
        active: true,
      })),
      true,
    );
  });
  installFetch(fetch, catalogs);
  renderPage();
  expect(await screen.findByText("Resultado líquido")).toBeVisible();
  fireEvent.click(
    await screen.findByRole("button", { name: "Carregar mais profissionais" }),
  );
  await screen.findByRole("option", { name: "Beatriz (inativo)" });
  expect(
    catalogs.mock.calls.some(
      ([url]) =>
        url.pathname.endsWith("/professionals") &&
        url.searchParams.get("offset") === "20",
    ),
  ).toBe(true);
  fireEvent.change(screen.getByLabelText("Profissional"), {
    target: { value: professional.id },
  });
  fireEvent.change(screen.getByLabelText("Serviço"), {
    target: { value: service.id },
  });
  fireEvent.change(screen.getByLabelText("Forma de pagamento"), {
    target: { value: "cash" },
  });
  draftPeriod(december);
  expect(screen.getByText("Resultado líquido")).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(2);

  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  const applied = await screen.findByLabelText("Filtros consultados");
  expect(applied).toHaveTextContent("Beatriz (inativo)");
  expect(applied).toHaveTextContent("Corte (inativo)");
  expect(applied).toHaveTextContent("Dinheiro");
  expect(screen.queryByText("Resultado líquido")).toBeNull();
  expect(
    screen.queryByRole("navigation", { name: "Paginação das despesas" }),
  ).toBeNull();
  expect(
    screen.getByText("Nenhum atendimento válido neste período."),
  ).toBeVisible();
  const requested = {
    ...december,
    professional_id: professional.id,
    service_id: service.id,
    payment_method: "cash",
    offset: "0",
    expense_offset: "0",
  };
  expect(query(fetch.mock.calls[2][0])).toMatchObject(requested);

  fireEvent.change(screen.getByLabelText("Profissional"), {
    target: { value: "" },
  });
  fireEvent.change(screen.getByLabelText("Serviço"), { target: { value: "" } });
  fireEvent.change(screen.getByLabelText("Forma de pagamento"), {
    target: { value: "" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Atualizar" }));
  await screen.findByLabelText("Filtros consultados");
  expect(query(fetch.mock.calls[3][0])).toMatchObject(requested);
  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  expect(await screen.findByText("Resultado líquido")).toBeVisible();
  expect(screen.queryByLabelText("Filtros consultados")).toBeNull();
  expect(query(fetch.mock.calls[4][0])).not.toHaveProperty("payment_method");
});

test("descarta o resultado de um filtro substituído durante o carregamento", async () => {
  let resolveOlder: (reply: Response) => void = () => {};
  const result = { ...dashboard(), expenses: undefined };
  const older = {
    ...result,
    summary: {
      completed_count: 1,
      revenue_cents: 9999,
      commission_cents: 0,
      average_ticket_cents: 9999,
    },
    service_records: {
      ...result.service_records,
      items: [
        {
          id: "5a00172f-c837-4163-8aaa-17abfca9b9c0",
          professional_id: "269b51ce-4749-432e-91c4-1033301942c0",
          professional_name: "Beatriz",
          service_id: "0b902963-f824-4ac4-9394-fab1104f77f0",
          service_name: "Corte",
          recognized_at: "2027-01-04T01:30:00Z",
          charged_amount_cents: 9999,
          commission_amount_cents: 0,
          payment_method: "pix",
        },
      ],
    },
  } satisfies Dashboard;
  const fetch = mockFetch(dashboard())
    .mockImplementationOnce(
      () => new Promise<Response>((resolve) => (resolveOlder = resolve)),
    )
    .mockResolvedValueOnce(Response.json(result));
  renderPage();
  await screen.findByText("Resultado líquido");
  const payment = screen.getByLabelText("Forma de pagamento");
  fireEvent.change(payment, { target: { value: "pix" } });
  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  fireEvent.change(payment, { target: { value: "cash" } });
  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  const applied = await screen.findByLabelText("Filtros consultados");
  expect(applied).toHaveTextContent("Dinheiro");
  expect((fetch.mock.calls[2][1] as RequestInit).signal?.aborted).toBe(true);
  await act(async () => resolveOlder(Response.json(older)));
  expect(screen.getByLabelText("Filtros consultados")).toHaveTextContent(
    "Dinheiro",
  );
  expect(screen.queryByText(/R\$\s*99,99/)).toBeNull();
});
