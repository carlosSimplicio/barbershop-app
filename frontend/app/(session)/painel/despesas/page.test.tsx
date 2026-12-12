import {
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
import type { Expense, ExpensesPage } from "@/lib/finance/expenses";

import ExpensesPageRoute from "./page";

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));

function session(role: AuthPrincipal["role"], passwordChangeRequired = false) {
  return Response.json({
    user_id: "4bb49346-9b95-419c-a7bd-4a2e2a8728ef",
    establishment_id: "076bbdc4-ab97-4e38-8fd6-5af7b0d52daf",
    email: "owner@example.test",
    role,
    password_change_required: passwordChangeRequired,
  } satisfies AuthPrincipal);
}

const overdue: Expense = {
  id: "8a7f2d8e-63f4-4b5f-9a0c-1d9b5c0f3e21",
  version: "0",
  description: "Aluguel fictício",
  category: { id: "rent", kind: "default", name: "Aluguel", active: true },
  amount_cents: 150000,
  planned_date: "2027-01-01",
  status: "planned",
  overdue: true,
};
const planned: Expense = {
  ...overdue,
  id: "0c6e7b5a-2f8d-4b9e-8f1a-7d3c5e9b1a42",
  description: "Uniformes fictícios",
  category: {
    id: "29a8a3f1-8d6c-4c1e-9d66-5a8e4b7f2c10",
    kind: "custom",
    name: "Uniformes",
    active: false,
  },
  amount_cents: 9900,
  planned_date: "2027-01-10",
  overdue: false,
};
const paid: Expense = {
  ...planned,
  description: "Água fictícia",
  status: "paid",
  paid_date: "2027-01-03",
};
const canceled: Expense = {
  ...paid,
  description: "Conta cancelada",
  status: "canceled",
  canceled_at: "2027-01-04T01:30:00Z",
  cancellation_reason: "Lançada por engano",
};

function page(
  status: Expense["status"],
  changes: Partial<ExpensesPage> = {},
): ExpensesPage {
  const expenses = {
    planned: [overdue, planned],
    paid: [paid],
    canceled: [canceled],
  }[status];
  return {
    status,
    expenses,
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

function renderPage() {
  render(
    <AuthProvider>
      <ExpensesPageRoute />
    </AuthProvider>,
  );
}

function mockFetch(...pages: (ExpensesPage | Response)[]) {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("owner"));
  for (const item of pages)
    fetch.mockResolvedValueOnce(
      item instanceof Response ? item : Response.json(item),
    );
  return fetch;
}

function requestedQuery(fetch: ReturnType<typeof vi.spyOn>, call: number) {
  const url = new URL(
    String(fetch.mock.calls[call][0]),
    "https://example.test",
  );
  expect(url.pathname).toBe("/api/v1/expenses");
  return Object.fromEntries(url.searchParams);
}

function chooseList(name: string) {
  fireEvent.click(
    within(
      screen.getByRole("group", { name: "Situação das despesas" }),
    ).getByRole("button", { name }),
  );
}

afterEach(() => {
  configureApiSessionObserver(null);
  replace.mockReset();
  vi.restoreAllMocks();
});

test("abre as previstas e identifica as atrasadas por texto", async () => {
  const fetch = mockFetch(page("planned"));
  renderPage();
  const items = within(
    await screen.findByRole("list", { name: "Despesas previstas" }),
  ).getAllByRole("listitem");
  expect(requestedQuery(fetch, 1)).toEqual({
    status: "planned",
    limit: "20",
    offset: "0",
  });
  expect(items[0]).toHaveTextContent("Aluguel fictício");
  expect(items[0]).toHaveTextContent("R$ 1.500,00");
  expect(items[0]).toHaveTextContent("Prevista para 01/01/2027");
  expect(items[0]).toHaveTextContent("Atrasada");
  expect(items[1]).toHaveTextContent("Uniformes (inativa)");
  expect(items[1]).toHaveTextContent("Prevista para 10/01/2027");
  expect(items[1]).not.toHaveTextContent("Atrasada");
  expect(screen.getByRole("button", { name: "Previstas" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  expect(screen.queryByLabelText("Data inicial")).toBeNull();
  expect(screen.getByRole("link", { name: "Despesas" })).toHaveAttribute(
    "aria-current",
    "page",
  );
});

test("mostra as pagas do período e as canceladas com a justificativa", async () => {
  const fetch = mockFetch(page("planned"), page("paid"), page("canceled"));
  renderPage();
  await screen.findByText("Aluguel fictício");

  chooseList("Pagas");
  const item = within(
    await screen.findByRole("list", { name: "Despesas pagas" }),
  ).getByRole("listitem");
  expect(requestedQuery(fetch, 2)).toEqual({
    status: "paid",
    limit: "20",
    offset: "0",
  });
  expect(item).toHaveTextContent("Paga em 03/01/2027");
  expect(item).toHaveTextContent("Prevista para 10/01/2027");
  expect(screen.getByLabelText("Data inicial")).toHaveValue("2027-01-01");
  expect(screen.getByLabelText("Data final")).toHaveValue("2027-01-04");
  expect(
    screen.getByText("Período consultado: 01/01/2027 a 04/01/2027"),
  ).toBeVisible();

  chooseList("Canceladas");
  const last = within(
    await screen.findByRole("list", { name: "Despesas canceladas" }),
  ).getByRole("listitem");
  // The instant belongs to the previous day in the establishment.
  expect(last).toHaveTextContent("Cancelada em 03/01/2027 às 22:30");
  expect(last).toHaveTextContent("Justificativa: Lançada por engano");
  expect(last).toHaveTextContent("Paga em 03/01/2027");
  expect(screen.queryByLabelText("Data inicial")).toBeNull();
});

test("valida o período, consulta as datas escolhidas e as mantém ao voltar para as pagas", async () => {
  const december = { start_date: "2026-12-01", end_date: "2026-12-31" };
  const fetch = mockFetch(
    page("planned"),
    page("paid"),
    page("paid", { ...december, has_more: true }),
    page("paid", { ...december, offset: 20 }),
    page("planned"),
    page("paid", december),
  );
  renderPage();
  await screen.findByText("Aluguel fictício");
  chooseList("Pagas");
  await screen.findByText("Água fictícia");
  const submit = screen.getByRole("button", { name: "Consultar" });
  fireEvent.change(screen.getByLabelText("Data final"), {
    target: { value: "2026-12-31" },
  });
  fireEvent.click(submit);
  expect(
    await screen.findByText(
      "Informe uma data final igual ou posterior à inicial.",
    ),
  ).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(3);

  fireEvent.change(screen.getByLabelText("Data inicial"), {
    target: { value: "2026-12-01" },
  });
  fireEvent.click(submit);
  await screen.findByText("Período consultado: 01/12/2026 a 31/12/2026");
  const request = { status: "paid", ...december, limit: "20" };
  expect(requestedQuery(fetch, 3)).toEqual({ ...request, offset: "0" });
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  await screen.findByText("Página 2");
  expect(requestedQuery(fetch, 4)).toEqual({ ...request, offset: "20" });

  chooseList("Previstas");
  await screen.findByText("Aluguel fictício");
  chooseList("Pagas");
  await screen.findByText("Água fictícia");
  expect(requestedQuery(fetch, 6)).toEqual({ ...request, offset: "0" });
  expect(screen.getByLabelText("Data inicial")).toHaveValue("2026-12-01");
});

test.each([
  ["Previstas", "planned", "Nenhuma despesa prevista."],
  ["Pagas", "paid", "Nenhuma despesa paga neste período."],
  ["Canceladas", "canceled", "Nenhuma despesa cancelada."],
] as const)("informa a lista vazia em %s", async (name, status, message) => {
  mockFetch(
    page("planned", { expenses: status === "planned" ? [] : [planned] }),
    page(status, { expenses: [] }),
  );
  renderPage();
  if (status !== "planned") {
    await screen.findByText("Uniformes fictícios");
    chooseList(name);
  }
  expect(await screen.findByText(message)).toBeVisible();
});

test("permite tentar novamente após falha e recusa resposta de outra lista", async () => {
  const fetch = mockFetch(
    new Response(null, { status: 503 }),
    page("paid"),
    page("planned"),
  );
  renderPage();
  const title = "Não foi possível consultar as despesas";
  expect(await screen.findByText(title)).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  expect(await screen.findByText(title)).toBeVisible();
  expect(screen.queryByText("Água fictícia")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  expect(await screen.findByText("Aluguel fictício")).toBeVisible();
});

test("descarta a resposta de uma lista substituída", async () => {
  let resolvePlanned: (response: Response) => void = () => {};
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("owner"))
    .mockImplementationOnce(
      () => new Promise<Response>((resolve) => (resolvePlanned = resolve)),
    )
    .mockResolvedValueOnce(Response.json(page("canceled")));
  renderPage();
  await screen.findByText("Carregando despesas…");
  chooseList("Canceladas");
  await screen.findByText("Conta cancelada");
  resolvePlanned(Response.json(page("planned")));
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(screen.queryByText("Aluguel fictício")).toBeNull();
  expect(screen.getByText("Conta cancelada")).toBeVisible();
});

test("volta à página anterior quando a posterior fica vazia", async () => {
  const fetch = mockFetch(
    page("planned", { has_more: true }),
    page("planned", { offset: 20, expenses: [] }),
    page("planned"),
  );
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(4));
  expect(requestedQuery(fetch, 3).offset).toBe("0");
  expect(await screen.findByText("Página 1")).toBeVisible();
});

test("pagina as pagas com o período exibido e atualiza a página atual", async () => {
  const fetch = mockFetch(
    page("planned"),
    page("paid", { has_more: true }),
    page("paid", { offset: 20 }),
    page("paid", { offset: 20 }),
  );
  renderPage();
  await screen.findByText("Aluguel fictício");
  chooseList("Pagas");
  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  await screen.findByText("Página 2");
  const request = {
    status: "paid",
    start_date: "2027-01-01",
    end_date: "2027-01-04",
    limit: "20",
    offset: "20",
  };
  expect(requestedQuery(fetch, 3)).toEqual(request);
  fireEvent.click(screen.getByRole("button", { name: "Atualizar lista" }));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(5));
  expect(requestedQuery(fetch, 4)).toEqual(request);
});

test("avisa sobre o modo somente leitura e mantém a consulta", async () => {
  mockFetch(
    page("planned", { can_write: false }),
    new Response(null, { status: 503 }),
  );
  renderPage();
  expect(await screen.findByText("Modo somente leitura")).toBeVisible();
  expect(screen.getByText("Aluguel fictício")).toBeVisible();
  // The notice stays while another list loads and after a failure.
  chooseList("Canceladas");
  expect(screen.getByText("Modo somente leitura")).toBeVisible();
  await screen.findByText("Não foi possível consultar as despesas");
  expect(screen.getByText("Modo somente leitura")).toBeVisible();
});

test("retira o conteúdo quando a sessão expira", async () => {
  mockFetch(
    page("planned"),
    Response.json(
      { code: "authentication_required", message: "Entre novamente." },
      { status: 401 },
    ),
  );
  renderPage();
  await screen.findByText("Aluguel fictício");
  fireEvent.click(screen.getByRole("button", { name: "Atualizar lista" }));
  await waitFor(() =>
    expect(screen.queryByRole("heading", { name: "Despesas" })).toBeNull(),
  );
  expect(screen.queryByText("Aluguel fictício")).toBeNull();
});

test("encaminha para a troca de senha quando ela passa a ser exigida", async () => {
  mockFetch(
    Response.json(
      { code: "password_change_required", request_id: "test", message: "x" },
      { status: 403 },
    ),
    session("owner", true),
  );
  renderPage();
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/testes"));
});

test("encaminha o profissional para a própria área", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"));
  renderPage();
  await waitFor(() => expect(replace).toHaveBeenCalled());
  expect(fetch).toHaveBeenCalledTimes(1);
});
