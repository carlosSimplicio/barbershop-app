import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";

import type { Expense } from "@/lib/finance/expenses";

import {
  canceledExpense,
  expensesPage,
  fakeExpensesApi,
  oldCategory,
  paidExpense,
  plannedExpense,
  refusal,
  renderExpenses,
  rent,
  signInOwner,
} from "./expenses.test-support";

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));
vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: vi.fn(),
}));

const lists = "GET /api/v1/expenses";
const base = `/api/v1/expenses/${plannedExpense.id}`;
const payment = `POST ${base}/payment`;
const reversal = `POST ${base}/payment-reversal`;
const cancellation = `POST ${base}/cancellation`;
const history = `GET ${base}/history`;

const pay = "Marcar como paga";
const undo = "Desfazer pagamento";
const cancel = "Cancelar despesa";
const past = "Histórico";

function confirmation(expense: Expense) {
  return Response.json({ expense, time_zone: "America/Sao_Paulo" });
}

async function showList(status: "Pagas" | "Canceladas") {
  fireEvent.click(screen.getByRole("button", { name: status }));
  await screen.findByRole("list", { name: `Despesas ${status.toLowerCase()}` });
}

async function openAction(action: string, title = action) {
  fireEvent.click(
    screen.getByRole("button", { name: `${action}: Aluguel fictício` }),
  );
  return within(await screen.findByRole("dialog", { name: title }));
}

const rowActions = () =>
  within(screen.getByRole("list", { name: /^Despesas/ }))
    .queryAllByRole("button")
    .map((button) => button.textContent);

beforeEach(() => {
  vi.restoreAllMocks();
  replace.mockReset();
  signInOwner();
});

test("oferece as ações conforme a situação da despesa", async () => {
  fakeExpensesApi({});
  await renderExpenses();
  expect(rowActions()).toEqual([pay, "Editar", cancel, past]);
  await showList("Pagas");
  expect(rowActions()).toEqual([undo, "Editar", cancel, past]);
  await showList("Canceladas");
  expect(rowActions()).toEqual([past]);
});

test("em modo somente leitura resta o histórico em todas as listas", async () => {
  fakeExpensesApi({
    [lists]: (_, url) =>
      Response.json(
        expensesPage(url.searchParams.get("status") as Expense["status"], {
          can_write: false,
        }),
      ),
  });
  await renderExpenses();
  expect(rowActions()).toEqual([past]);
  await showList("Pagas");
  expect(rowActions()).toEqual([past]);
  await showList("Canceladas");
  expect(rowActions()).toEqual([past]);
});

test("paga com o dia atual do estabelecimento, atualiza a lista e devolve o foco", async () => {
  const api = fakeExpensesApi({ [payment]: () => confirmation(paidExpense) });
  await renderExpenses();
  const dialog = await openAction(pay);
  const date = dialog.getByLabelText("Data do pagamento");
  expect(date).toHaveValue("2027-01-04");
  api.set(lists, () =>
    Response.json(expensesPage("planned", { expenses: [] })),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(await dialog.findByText("Despesa paga")).toBeVisible();
  expect(api.to(payment).map((call) => call.body)).toEqual([
    { version: "0", paid_date: "2027-01-04" },
  ]);
  await screen.findByText("Nenhuma despesa prevista.");
  expect(api.to(lists)).toHaveLength(2);
  fireEvent.click(dialog.getByRole("button", { name: "Fechar" }));
  expect(
    screen.getByRole("region", { name: "Lista de despesas" }),
  ).toHaveFocus();
});

test("não envia sem data e mostra no campo a data futura recusada", async () => {
  const message = "A data do pagamento não pode ser futura.";
  const api = fakeExpensesApi({
    [payment]: () =>
      refusal(400, "validation_failed", {
        field: "paid_date",
        code: "future_paid_date",
        message,
      }),
  });
  await renderExpenses();
  const dialog = await openAction(pay);
  const date = dialog.getByLabelText("Data do pagamento");
  const confirm = dialog.getByRole("button", { name: "Confirmar" });
  fireEvent.change(date, { target: { value: "" } });
  fireEvent.click(confirm);
  expect(
    dialog.getByText("Informe uma data de pagamento válida."),
  ).toBeVisible();
  expect(date).toHaveFocus();
  // A browser turns a year typed as 26 into 0026.
  fireEvent.change(date, { target: { value: "0026-12-12" } });
  fireEvent.click(confirm);
  expect(
    dialog.getByText("Informe uma data de pagamento a partir de 01/01/2000."),
  ).toBeVisible();
  expect(api.to(payment)).toHaveLength(0);
  fireEvent.change(date, { target: { value: "2027-01-09" } });
  fireEvent.click(confirm);
  expect(await dialog.findByText(message)).toBeVisible();
  await waitFor(() => expect(date).toHaveFocus());
  expect(api.to(lists)).toHaveLength(1);
});

test("relê a lista ao fechar depois de uma confirmação ilegível", async () => {
  const api = fakeExpensesApi({
    [payment]: () => new Response("<html>", { status: 200 }),
  });
  await renderExpenses();
  const dialog = await openAction(pay);
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  await dialog.findByText("Não foi possível marcar como paga");
  fireEvent.click(dialog.getByRole("button", { name: "Voltar" }));
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));
});

test.each([
  [undo, reversal, plannedExpense, "Pagamento desfeito"],
  [cancel, cancellation, canceledExpense, "Despesa cancelada"],
] as const)(
  "%s exige justificativa",
  async (action, route, result, success) => {
    const api = fakeExpensesApi({ [route]: () => confirmation(result) });
    await renderExpenses();
    await showList("Pagas");
    const dialog = await openAction(action);
    expect(dialog.queryByText("O cancelamento é definitivo") !== null).toBe(
      action === cancel,
    );
    const reason = dialog.getByLabelText("Justificativa");
    const confirm = dialog.getByRole("button", { name: "Confirmar" });
    fireEvent.change(reason, { target: { value: "   " } });
    fireEvent.click(confirm);
    expect(dialog.getByText("Informe uma justificativa.")).toBeVisible();
    expect(reason).toHaveFocus();
    expect(api.to(route)).toHaveLength(0);
    fireEvent.change(reason, { target: { value: " Lançada por engano " } });
    fireEvent.click(confirm);
    expect(await dialog.findByText(success)).toBeVisible();
    expect(api.to(route).map((call) => call.body)).toEqual([
      { version: "1", reason: "Lançada por engano" },
    ]);
    await waitFor(() => expect(api.to(lists)).toHaveLength(3));
  },
);

test("conserva a justificativa depois de uma falha e relê a lista ao desistir", async () => {
  const api = fakeExpensesApi({
    [cancellation]: () => Promise.reject(new TypeError("network")),
  });
  await renderExpenses();
  const dialog = await openAction(cancel);
  const reason = dialog.getByLabelText("Justificativa");
  fireEvent.change(reason, { target: { value: "Lançada por engano" } });
  const confirm = dialog.getByRole("button", { name: "Confirmar" });
  fireEvent.click(confirm);
  expect(
    await dialog.findByText("Não foi possível cancelar a despesa"),
  ).toBeVisible();
  await waitFor(() => expect(confirm).toBeEnabled());
  // An answer about another expense does not confirm this one.
  api.set(cancellation, () => confirmation({ ...canceledExpense, id: "x" }));
  fireEvent.click(confirm);
  await waitFor(() => expect(api.to(cancellation)).toHaveLength(2));
  await waitFor(() => expect(confirm).toBeEnabled());
  expect(reason).toHaveValue("Lançada por engano");
  fireEvent.change(reason, { target: { value: "Outra" } });
  expect(api.to(lists)).toHaveLength(1);
  fireEvent.click(dialog.getByRole("button", { name: "Voltar" }));
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));
});

test.each([
  [409, "expense_changed"],
  [404, "not_found"],
])("orienta a atualizar a lista quando recebe %s", async (status, code) => {
  const api = fakeExpensesApi({ [payment]: () => refusal(status, code) });
  await renderExpenses();
  const dialog = await openAction(pay);
  const confirm = dialog.getByRole("button", { name: "Confirmar" });
  fireEvent.click(confirm);
  expect(await dialog.findByText("A despesa mudou")).toBeVisible();
  expect(confirm).toBeDisabled();
  fireEvent.click(dialog.getByRole("button", { name: "Atualizar lista" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(api.to(lists)).toHaveLength(2);
});

test("retira as alterações quando o acesso expira durante o envio", async () => {
  fakeExpensesApi({ [payment]: () => refusal(403, "read_only") });
  await renderExpenses();
  const dialog = await openAction(pay);
  const confirm = dialog.getByRole("button", { name: "Confirmar" });
  fireEvent.click(confirm);
  expect(await dialog.findByText("Modo somente leitura")).toBeVisible();
  expect(confirm).toBeDisabled();
  fireEvent.click(dialog.getByRole("button", { name: "Voltar" }));
  expect(rowActions()).toEqual([past]);
  expect(
    screen.getByRole("region", { name: "Lista de despesas" }),
  ).toHaveFocus();
});

const planned = {
  description: "Aluguel fictício",
  category: rent,
  amount_cents: 150000,
  planned_date: "2027-01-05",
  status: "planned" as const,
};
const paid = { ...planned, status: "paid" as const, paid_date: "2027-01-04" };
const item = {
  changed_at: "2027-01-04T15:00:00Z",
  actor: { source: "staff", role: "owner" },
};

function historyPage(offset: number, items: object[], hasMore = false) {
  return Response.json({
    expense_id: plannedExpense.id,
    time_zone: "America/Sao_Paulo",
    limit: 20,
    offset,
    has_more: hasMore,
    items,
  });
}

test("mostra autor, instante, mudanças e justificativa dos cinco tipos de alteração", async () => {
  const api = fakeExpensesApi({
    [history]: () =>
      historyPage(0, [
        {
          ...item,
          id: "5",
          kind: "canceled",
          reason: "Lançada por engano",
          before: planned,
          after: { ...planned, status: "canceled" },
        },
        {
          ...item,
          id: "4",
          kind: "payment_reverted",
          reason: "Pagamento devolvido",
          before: paid,
          after: planned,
        },
        { ...item, id: "3", kind: "paid", before: planned, after: paid },
        {
          ...item,
          id: "2",
          kind: "edited",
          before: { ...planned, category: oldCategory, amount_cents: 9900 },
          after: planned,
        },
        { ...item, id: "1", kind: "created", after: planned },
      ]),
  });
  await renderExpenses();
  const dialog = await openAction(past, "Histórico da despesa");
  const entries = within(
    await dialog.findByRole("list", { name: "Alterações" }),
  ).getAllByRole("listitem");
  const texts = entries.map((entry) => entry.textContent?.replaceAll(" ", " "));
  expect(texts).toHaveLength(5);
  for (const text of texts) {
    expect(text).toContain("04/01/2027 às 12:00");
    expect(text).toContain("Proprietário");
  }
  for (const [index, expected] of [
    [0, "Despesa cancelada"],
    [0, "Situação: Prevista → Cancelada"],
    [0, "Justificativa: Lançada por engano"],
    [1, "Pagamento desfeito"],
    [1, "Data do pagamento: 04/01/2027 → sem data"],
    [1, "Justificativa: Pagamento devolvido"],
    [2, "Despesa paga"],
    [2, "Data do pagamento: sem data → 04/01/2027"],
    [3, "Despesa editada"],
    [3, "Categoria: Antiga → Aluguel"],
    [3, "Valor: R$ 99,00 → R$ 1.500,00"],
    [4, "Despesa cadastrada"],
    [4, "Data prevista: 05/01/2027"],
  ] as const)
    expect(texts[index]).toContain(expected);
  expect(texts[4]).not.toContain("Data do pagamento");
  // Only what changed is listed.
  expect(texts[3]).not.toContain("Descrição");
  expect(api.to(history)[0].query.get("offset")).toBe("0");
  fireEvent.click(dialog.getByRole("button", { name: "Fechar" }));
  expect(
    screen.getByRole("button", { name: "Histórico: Aluguel fictício" }),
  ).toHaveFocus();
});

test("recupera o histórico depois de uma falha e navega entre as páginas", async () => {
  const api = fakeExpensesApi({
    [history]: () => Promise.reject(new TypeError("network")),
  });
  await renderExpenses();
  const dialog = await openAction(past, "Histórico da despesa");
  await dialog.findByText("Não foi possível carregar o histórico");
  api.set(history, (_, url) =>
    historyPage(
      Number(url.searchParams.get("offset")),
      [{ ...item, id: "1", kind: "created", after: planned }],
      url.searchParams.get("offset") === "0",
    ),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Tentar novamente" }));
  await dialog.findByText("Despesa cadastrada");
  fireEvent.click(dialog.getByRole("button", { name: "Próxima" }));
  await dialog.findByText("Página 2");
  expect(api.to(history).at(-1)?.query.get("offset")).toBe("20");
});

test("retira o conteúdo quando a sessão termina na consulta do histórico", async () => {
  fakeExpensesApi({
    [history]: () => refusal(401, "authentication_required"),
  });
  await renderExpenses();
  await openAction(past, "Histórico da despesa");
  await waitFor(() => expect(screen.queryByText("Despesas")).toBeNull());
});

test("começa o pagamento no dia atual e avisa quando a data fica fora do período consultado", async () => {
  fakeExpensesApi({
    [payment]: () => confirmation({ ...paidExpense, paid_date: "2026-12-20" }),
  });
  const now = vi.spyOn(Date, "now");
  // 23:59 and 00:01 in São Paulo.
  now.mockReturnValue(Date.parse("2027-01-05T02:59:00Z"));
  await renderExpenses();
  now.mockReturnValue(Date.parse("2027-01-05T03:01:00Z"));
  const dialog = await openAction(pay);
  const date = dialog.getByLabelText("Data do pagamento");
  expect(date).toHaveValue("2027-01-05");
  fireEvent.change(date, { target: { value: "2026-12-20" } });
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(
    await dialog.findByText(/Paga em 20\/12\/2026, fora do período consultado/),
  ).toBeVisible();
});

test("usa o dia da lista atualizada para o período padrão das pagas", async () => {
  const before = "2027-01-31";
  const after = "2027-02-01";
  const api = fakeExpensesApi({
    [lists]: () => Response.json(expensesPage("planned", { today: before })),
    [payment]: () => confirmation({ ...paidExpense, paid_date: before }),
  });
  await renderExpenses();
  const dialog = await openAction(pay);
  expect(dialog.getByLabelText("Data do pagamento")).toHaveValue(before);
  api.set(lists, () =>
    Response.json(expensesPage("planned", { today: after, expenses: [] })),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(
    await dialog.findByText(/Paga em 31\/01\/2027, fora do período consultado/),
  ).toBeVisible();
});

test.each([
  ["de outra despesa", { expense_id: "other" }],
  ["de outra página", { offset: 20 }],
  [
    "sem a justificativa obrigatória",
    {
      items: [
        {
          ...item,
          id: "1",
          kind: "canceled",
          before: planned,
          after: { ...planned, status: "canceled" },
        },
      ],
    },
  ],
])("recusa um histórico %s", async (_, changes) => {
  fakeExpensesApi({
    [history]: () =>
      Response.json({
        expense_id: plannedExpense.id,
        time_zone: "America/Sao_Paulo",
        limit: 20,
        offset: 0,
        has_more: false,
        items: [{ ...item, id: "1", kind: "created", after: planned }],
        ...changes,
      }),
  });
  await renderExpenses();
  const dialog = await openAction(past, "Histórico da despesa");
  expect(
    await dialog.findByText("Não foi possível carregar o histórico"),
  ).toBeVisible();
});
