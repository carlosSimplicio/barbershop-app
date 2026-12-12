import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";

import type { Expense } from "@/lib/finance/expenses";

import {
  expensesPage,
  fakeExpensesApi,
  oldCategory,
  paidExpense,
  plannedExpense,
  refusal,
  renderExpenses,
  rent,
  signInOwner,
  uniforms,
} from "./expenses.test-support";

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));
vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: vi.fn(),
}));

const lists = "GET /api/v1/expenses";
const create = "POST /api/v1/expenses";
const edit = `PATCH /api/v1/expenses/${plannedExpense.id}`;

function formApi() {
  return fakeExpensesApi({
    "GET /api/v1/expense-categories": () =>
      Response.json({
        categories: [rent, oldCategory, uniforms],
        can_write: true,
      }),
  });
}

function confirmation(expense: Expense, status = 200) {
  return Response.json({ expense, time_zone: "America/Sao_Paulo" }, { status });
}

async function openForm(button: string, title: string) {
  fireEvent.click(screen.getByRole("button", { name: button }));
  const dialog = within(await screen.findByRole("dialog", { name: title }));
  await dialog.findByRole("option", { name: "Uniformes" });
  return dialog;
}

const openCreation = () => openForm("Nova despesa", "Nova despesa");

type Dialog = Awaited<ReturnType<typeof openForm>>;

function fill(dialog: Dialog, values: Record<string, string>) {
  for (const [label, value] of Object.entries(values))
    fireEvent.change(dialog.getByLabelText(label), { target: { value } });
}

const basics = {
  Descrição: " Aluguel fictício ",
  Categoria: "rent",
  Valor: "1500,00",
};

beforeEach(() => {
  vi.restoreAllMocks();
  replace.mockReset();
  signInOwner();
});

test("cadastra uma despesa prevista somente com categorias ativas", async () => {
  const api = formApi();
  api.set(create, () => confirmation(plannedExpense, 201));
  await renderExpenses();
  const dialog = await openCreation();
  expect(
    within(dialog.getByLabelText("Categoria"))
      .getAllByRole("option")
      .map((option) => option.textContent),
  ).toEqual(["Selecione", "Aluguel", "Uniformes"]);
  expect(dialog.queryByLabelText("Data do pagamento")).toBeNull();
  fill(dialog, { ...basics, "Data prevista": "2027-01-05" });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  expect(await dialog.findByText("Despesa cadastrada")).toBeVisible();
  expect(api.to(create)).toHaveLength(1);
  expect(api.to(create)[0].body).toEqual({
    operation_key: expect.stringMatching(/^[0-9a-f-]{36}$/),
    description: "Aluguel fictício",
    category_id: "rent",
    amount_cents: 150000,
    planned_date: "2027-01-05",
    status: "planned",
    time_zone: "America/Sao_Paulo",
  });
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));
  fireEvent.click(dialog.getByRole("button", { name: "Fechar" }));
  expect(screen.getByRole("button", { name: "Nova despesa" })).toHaveFocus();
});

test("a data prevista acompanha a do pagamento até ser editada", async () => {
  const api = formApi();
  api.set(create, () =>
    confirmation({ ...paidExpense, paid_date: "2026-12-20" }, 201),
  );
  await renderExpenses();
  const dialog = await openCreation();
  fill(dialog, basics);
  fireEvent.click(dialog.getByLabelText("Já foi paga"));
  const planned = dialog.getByLabelText("Data prevista");
  expect(dialog.getByLabelText("Data do pagamento")).toHaveValue("2027-01-04");
  expect(planned).toHaveValue("2027-01-04");
  fill(dialog, { "Data do pagamento": "2026-12-20" });
  expect(planned).toHaveValue("2026-12-20");
  fill(dialog, { "Data prevista": "2026-12-10" });
  fill(dialog, { "Data do pagamento": "2026-12-21" });
  expect(planned).toHaveValue("2026-12-10");

  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  // The default period starts on the first day of the current month.
  expect(
    await dialog.findByText(/Paga em 20\/12\/2026, fora do período consultado/),
  ).toBeVisible();
  expect(api.to(create)[0].body).toMatchObject({
    status: "paid",
    paid_date: "2026-12-21",
    planned_date: "2026-12-10",
  });
  await screen.findByRole("list", { name: "Despesas pagas" });
  expect(api.to(lists)[1].query.get("status")).toBe("paid");
});

test("valida o preenchimento antes de enviar e foca o primeiro campo recusado", async () => {
  const api = formApi();
  await renderExpenses();
  const dialog = await openCreation();
  const submit = dialog.getByRole("button", { name: "Cadastrar" });
  fireEvent.click(submit);
  for (const message of [
    "Informe uma descrição com até 120 caracteres.",
    "Escolha uma categoria ativa.",
    "Informe um valor de R$ 0,01 a R$ 9.999.999,99.",
    "Informe uma data prevista válida.",
  ])
    expect(dialog.getByText(message)).toBeVisible();
  expect(dialog.getByLabelText("Descrição")).toHaveFocus();
  for (const amount of ["0", "10000000,00", "1.500,00", "abc"]) {
    fill(dialog, { ...basics, Valor: amount, "Data prevista": "2027-01-05" });
    fireEvent.click(submit);
    expect(dialog.getByLabelText("Valor")).toHaveFocus();
    // The limits in the message have separators, which the field refuses.
    expect(dialog.getByLabelText("Valor")).toHaveAccessibleDescription(
      /sem separador de milhar/,
    );
  }
  expect(api.to(create)).toHaveLength(0);
});

test("recusa em despesa paga datas com o ano digitado incompleto", async () => {
  const api = formApi();
  await renderExpenses();
  const dialog = await openCreation();
  fill(dialog, basics);
  fireEvent.click(dialog.getByLabelText("Já foi paga"));
  fill(dialog, { "Data do pagamento": "0026-12-12" });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  expect(
    dialog.getByText("Informe uma data de pagamento a partir de 01/01/2000."),
  ).toBeVisible();
  expect(
    dialog.getByText("Informe uma data prevista a partir de 01/01/2000."),
  ).toBeVisible();
  expect(dialog.getByLabelText("Data do pagamento")).toHaveFocus();
  expect(api.to(create)).toHaveLength(0);
});

test("mostra no campo a data recusada pela API e troca a chave quando os dados mudam", async () => {
  const api = formApi();
  const message = "Informe uma data prevista a partir de hoje.";
  api.set(create, () =>
    refusal(400, "validation_failed", {
      field: "planned_date",
      code: "past_planned_date",
      message,
    }),
  );
  await renderExpenses();
  const dialog = await openCreation();
  fill(dialog, { ...basics, "Data prevista": "2027-01-03" });
  const submit = dialog.getByRole("button", { name: "Cadastrar" });
  fireEvent.click(submit);
  expect(await dialog.findByText(message)).toBeVisible();
  const planned = dialog.getByLabelText("Data prevista");
  await waitFor(() => expect(planned).toHaveFocus());
  api.set(create, () => confirmation(plannedExpense, 201));
  fill(dialog, { "Data prevista": "2027-01-05" });
  expect(dialog.queryByText(message)).toBeNull();
  fireEvent.click(submit);
  await dialog.findByText("Despesa cadastrada");
  const [first, second] = api.to(create).map((call) => call.body) as {
    operation_key: string;
  }[];
  expect(second.operation_key).not.toBe(first.operation_key);
});

test("depois de uma falha sem resultado, rascunho e chave sobrevivem ao fechamento", async () => {
  const api = formApi();
  api.set(create, () => Promise.reject(new TypeError("network")));
  await renderExpenses();
  let dialog = await openCreation();
  fill(dialog, { ...basics, "Data prevista": "2027-01-05" });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  expect(
    await dialog.findByText("Não foi possível salvar a despesa"),
  ).toBeVisible();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  // The expense may exist, so the list is read again.
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));
  await screen.findByRole("list", { name: "Despesas previstas" });

  dialog = await openCreation();
  expect(
    dialog.getByText("A última tentativa pode ter sido registrada"),
  ).toBeVisible();
  expect(dialog.getByLabelText("Descrição")).toHaveValue(" Aluguel fictício ");
  expect(dialog.getByLabelText("Categoria")).toHaveValue("rent");
  api.set(create, () => confirmation(plannedExpense, 201));
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  await dialog.findByText("Despesa cadastrada");
  const [first, second] = api.to(create).map((call) => call.body);
  expect(second).toEqual(first);
  fireEvent.click(dialog.getByRole("button", { name: "Fechar" }));
  await screen.findByRole("list", { name: "Despesas previstas" });
  dialog = await openCreation();
  expect(dialog.getByLabelText("Descrição")).toHaveValue("");
});

test("repete o cadastro original quando sua categoria foi desativada", async () => {
  const api = formApi();
  api.set(create, networkFailure);
  await renderExpenses();
  let dialog = await openCreation();
  fill(dialog, {
    ...basics,
    Categoria: uniforms.id,
    "Data prevista": "2027-01-05",
  });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  await dialog.findByText("Não foi possível salvar a despesa");
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));

  const inactive = { ...uniforms, active: false };
  api.set("GET /api/v1/expense-categories", () =>
    Response.json({ categories: [rent, inactive], can_write: true }),
  );
  api.set(create, () =>
    confirmation({ ...plannedExpense, category: inactive }, 201),
  );
  fireEvent.click(screen.getByRole("button", { name: "Nova despesa" }));
  dialog = within(await screen.findByRole("dialog", { name: "Nova despesa" }));
  await dialog.findByRole("option", { name: "Aluguel" });
  expect(dialog.queryByRole("option", { name: uniforms.name })).toBeNull();

  fill(dialog, { Categoria: rent.id, Valor: "32,00" });
  fireEvent.click(dialog.getByRole("button", { name: "Repetir tentativa" }));
  expect(dialog.getByLabelText("Valor")).toHaveValue(basics.Valor);
  await dialog.findByText("Despesa cadastrada");
  expect(api.to(create).map(({ body }) => body)).toEqual([
    api.to(create)[0].body,
    api.to(create)[0].body,
  ]);
});

test("relê a lista quando o fuso mudou e conserva o preenchimento", async () => {
  const api = formApi();
  await renderExpenses();
  const dialog = await openCreation();
  fill(dialog, { ...basics, "Data prevista": "2027-01-05" });
  api.set(create, () => refusal(409, "time_zone_changed"));
  api.set(lists, () =>
    Response.json(expensesPage("planned", { time_zone: "America/Manaus" })),
  );
  const submit = dialog.getByRole("button", { name: "Cadastrar" });
  fireEvent.click(submit);
  expect(
    await dialog.findByText("O fuso do estabelecimento mudou"),
  ).toBeVisible();
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));
  await waitFor(() => expect(submit).toBeEnabled());
  api.set(create, () => confirmation(plannedExpense, 201));
  fireEvent.click(submit);
  await dialog.findByText("Despesa cadastrada");
  expect(api.to(create)[1].body).toMatchObject({ time_zone: "America/Manaus" });
});

test("edita sem justificativa, com a categoria inativa atual identificada", async () => {
  const current = { ...plannedExpense, category: oldCategory };
  const api = formApi();
  api.set(lists, () =>
    Response.json(expensesPage("planned", { expenses: [current] })),
  );
  api.set(edit, () =>
    confirmation({ ...current, version: "1", amount_cents: 9900 }),
  );
  await renderExpenses();
  const dialog = await openForm("Editar: Aluguel fictício", "Editar despesa");
  expect(dialog.getByLabelText("Descrição")).toHaveValue("Aluguel fictício");
  expect(dialog.getByLabelText("Categoria")).toHaveDisplayValue(
    "Antiga (inativa)",
  );
  expect(dialog.getByLabelText("Valor")).toHaveValue("1500,00");
  expect(dialog.getByLabelText("Data prevista")).toHaveValue("2027-01-05");
  for (const label of [/justificativa/i, "Já foi paga", "Data do pagamento"])
    expect(dialog.queryByLabelText(label)).toBeNull();
  fill(dialog, { Valor: "99" });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByText("Despesa atualizada")).toBeVisible();
  expect(api.to(edit)[0].body).toEqual({
    version: "0",
    description: "Aluguel fictício",
    category_id: oldCategory.id,
    amount_cents: 9900,
    planned_date: "2027-01-05",
  });
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));
});

test("edita a data de pagamento de uma despesa paga", async () => {
  const api = formApi();
  api.set(edit, () =>
    confirmation({ ...paidExpense, version: "2", paid_date: "2027-01-02" }),
  );
  await renderExpenses();
  fireEvent.click(screen.getByRole("button", { name: "Pagas" }));
  await screen.findByRole("list", { name: "Despesas pagas" });
  const dialog = await openForm("Editar: Aluguel fictício", "Editar despesa");
  expect(dialog.getByLabelText("Data do pagamento")).toHaveValue("2027-01-04");
  fill(dialog, { "Data do pagamento": "2027-01-02" });
  // The planned date already exists, so it does not follow the payment.
  expect(dialog.getByLabelText("Data prevista")).toHaveValue("2027-01-05");
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await dialog.findByText("Despesa atualizada");
  expect(api.to(edit)[0].body).toMatchObject({
    version: "1",
    paid_date: "2027-01-02",
    planned_date: "2027-01-05",
  });
});

test.each([
  [409, "expense_changed"],
  [404, "not_found"],
])(
  "orienta a atualizar a lista quando a edição recebe %s",
  async (status, code) => {
    const api = formApi();
    api.set(edit, () => refusal(status, code));
    await renderExpenses();
    const dialog = await openForm("Editar: Aluguel fictício", "Editar despesa");
    fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
    expect(await dialog.findByText("A despesa mudou")).toBeVisible();
    fireEvent.click(dialog.getByRole("button", { name: "Atualizar lista" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(api.to(lists)).toHaveLength(2);
  },
);

test("bloqueia o cadastro quando a consulta de categorias informa que o acesso expirou", async () => {
  const api = formApi();
  await renderExpenses();
  api.set("GET /api/v1/expense-categories", () =>
    Response.json({ categories: [rent, uniforms], can_write: false }),
  );
  const dialog = await openCreation();
  expect(dialog.getByRole("button", { name: "Cadastrar" })).toBeDisabled();
  expect(dialog.getByLabelText("Descrição")).toBeDisabled();
  expect(dialog.getByText("Modo somente leitura")).toBeVisible();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(screen.getByRole("button", { name: "Nova despesa" })).toBeDisabled();
  expect(api.to(create)).toHaveLength(0);
});

test("uma lista iniciada antes da recusa de escrita não reabilita o cadastro", async () => {
  const api = formApi();
  await renderExpenses();
  const delayedList = Promise.withResolvers<Response>();
  api.set(lists, () => delayedList.promise);
  fireEvent.click(screen.getByRole("button", { name: "Pagas" }));
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));

  api.set("GET /api/v1/expense-categories", () =>
    Response.json({ categories: [rent, uniforms], can_write: false }),
  );
  const dialog = await openCreation();
  expect(dialog.getByRole("button", { name: "Cadastrar" })).toBeDisabled();
  delayedList.resolve(Response.json(expensesPage("paid")));
  await screen.findByText("Período consultado: 01/01/2027 a 04/01/2027");
  expect(dialog.getByRole("button", { name: "Cadastrar" })).toBeDisabled();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(screen.getByRole("button", { name: "Nova despesa" })).toBeDisabled();
});

test("bloqueia o envio quando o acesso expira e mantém a consulta", async () => {
  const api = formApi();
  api.set(edit, () => refusal(403, "read_only"));
  await renderExpenses();
  const dialog = await openForm("Editar: Aluguel fictício", "Editar despesa");
  const submit = dialog.getByRole("button", { name: "Salvar" });
  fireEvent.click(submit);
  expect(await dialog.findByText("Modo somente leitura")).toBeVisible();
  expect(submit).toBeDisabled();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(screen.getByRole("button", { name: "Nova despesa" })).toBeDisabled();
  expect(
    screen.queryByRole("button", { name: "Editar: Aluguel fictício" }),
  ).toBeNull();
});

test("oferece no cadastro uma categoria criada pouco antes", async () => {
  const api = formApi();
  await renderExpenses();
  let dialog = await openCreation();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  api.set("GET /api/v1/expense-categories", () =>
    Response.json({
      categories: [rent, { ...uniforms, id: "new", name: "Café" }, uniforms],
      can_write: true,
    }),
  );
  dialog = await openCreation();
  expect(dialog.getByRole("option", { name: "Café" })).toBeInTheDocument();
});

test("mostra uma falha geral quando a recusa não pertence a um campo visível", async () => {
  const api = formApi();
  api.set(create, () =>
    refusal(400, "validation_failed", {
      field: "time_zone",
      code: "invalid_time_zone",
      message: "Informe um fuso horário válido.",
    }),
  );
  await renderExpenses();
  const dialog = await openCreation();
  fill(dialog, { ...basics, "Data prevista": "2027-01-05" });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  expect(
    await dialog.findByText("Não foi possível salvar a despesa"),
  ).toBeVisible();
});

test("informa a categoria desativada durante o preenchimento e relê as opções", async () => {
  const api = formApi();
  const message = "Escolha uma categoria ativa.";
  await renderExpenses();
  const dialog = await openCreation();
  fill(dialog, {
    ...basics,
    Categoria: uniforms.id,
    "Data prevista": "2027-01-05",
  });
  api.set(create, () =>
    refusal(400, "validation_failed", {
      field: "category_id",
      code: "category_unavailable",
      message,
    }),
  );
  api.set("GET /api/v1/expense-categories", () =>
    Response.json({
      categories: [rent, { ...uniforms, active: false }],
      can_write: true,
    }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  expect(await dialog.findByText(message)).toBeVisible();
  await waitFor(() =>
    expect(dialog.queryByRole("option", { name: "Uniformes" })).toBeNull(),
  );
  expect(dialog.getByLabelText("Categoria")).toHaveValue("");
  expect(dialog.getByText(message)).toBeVisible();
});

const networkFailure = () => Promise.reject(new TypeError("network"));

function sentKeys(api: ReturnType<typeof formApi>) {
  return api
    .to(create)
    .map((call) => (call.body as { operation_key: string }).operation_key);
}

test("recupera a chave de cada tentativa incerta, mesmo depois de enviar outros dados e reabrir", async () => {
  const api = formApi();
  api.set(create, networkFailure);
  await renderExpenses();
  let dialog = await openCreation();
  const failed = "Não foi possível salvar a despesa";
  const send = async (date: string) => {
    fill(dialog, { "Data prevista": date });
    fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
    await dialog.findByText(failed);
  };
  fill(dialog, basics);
  await send("2027-01-05");
  await send("2027-01-06");
  await send("2027-01-05");
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  await screen.findByRole("list", { name: "Despesas previstas" });
  dialog = await openCreation();
  await send("2027-01-06");
  const keys = sentKeys(api);
  expect(keys[1]).not.toBe(keys[0]);
  expect(keys[2]).toBe(keys[0]);
  expect(keys[3]).toBe(keys[1]);
});

test("trata como incerta uma confirmação ilegível e repete com a mesma chave", async () => {
  const api = formApi();
  api.set(create, () => new Response("<html>", { status: 201 }));
  await renderExpenses();
  let dialog = await openCreation();
  fill(dialog, { ...basics, "Data prevista": "2027-01-05" });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  await dialog.findByText("Não foi possível salvar a despesa");
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));
  await screen.findByRole("list", { name: "Despesas previstas" });

  dialog = await openCreation();
  api.set(create, () => confirmation(plannedExpense, 201));
  fireEvent.click(dialog.getByRole("button", { name: "Repetir tentativa" }));
  await dialog.findByText("Despesa cadastrada");
  const [first, second] = api.to(create).map((call) => call.body);
  expect(second).toEqual(first);
});

const uncertainWarning = "A última tentativa pode ter sido registrada";

async function failCreation(dialog: Dialog, date: string) {
  fill(dialog, { ...basics, "Data prevista": date });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  await dialog.findByText("Não foi possível salvar a despesa");
}

async function reopenCreation(dialog: Dialog) {
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  await screen.findByRole("list", { name: "Despesas previstas" });
  return openCreation();
}

test("uma recusa definitiva da repetição encerra a tentativa incerta", async () => {
  const api = formApi();
  api.set(create, networkFailure);
  await renderExpenses();
  let dialog = await openCreation();
  await failCreation(dialog, "2027-01-05");
  const message = "Informe uma data prevista a partir de hoje.";
  api.set(create, () =>
    refusal(400, "validation_failed", {
      field: "planned_date",
      code: "past_planned_date",
      message,
    }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Repetir tentativa" }));
  await dialog.findByText(message);
  fill(dialog, { "Data prevista": "2027-01-06" });
  expect(dialog.queryByText(uncertainWarning)).toBeNull();

  dialog = await reopenCreation(dialog);
  expect(dialog.queryByText(uncertainWarning)).toBeNull();
  expect(dialog.getByLabelText("Descrição")).toHaveValue("");
});

test("a recusa de uma tentativa conserva outra que continua incerta", async () => {
  const api = formApi();
  api.set(create, networkFailure);
  await renderExpenses();
  let dialog = await openCreation();
  await failCreation(dialog, "2027-01-05");
  await failCreation(dialog, "2027-01-06");
  api.set(create, () => refusal(409, "operation_conflict"));
  await failCreation(dialog, "2027-01-06");

  dialog = await reopenCreation(dialog);
  expect(dialog.getByText(uncertainWarning)).toBeVisible();
  expect(dialog.getByLabelText("Data prevista")).toHaveValue("2027-01-05");
  api.set(create, () => confirmation(plannedExpense, 201));
  fireEvent.click(dialog.getByRole("button", { name: "Repetir tentativa" }));
  await dialog.findByText("Despesa cadastrada");
  expect(api.to(create)[3].body).toEqual(api.to(create)[0].body);
});

test("uma recusa anterior à conferência da chave mantém a tentativa incerta", async () => {
  const api = formApi();
  api.set(create, networkFailure);
  await renderExpenses();
  let dialog = await openCreation();
  await failCreation(dialog, "2027-01-05");
  api.set(create, () => refusal(403, "csrf_failed"));
  await failCreation(dialog, "2027-01-05");

  dialog = await reopenCreation(dialog);
  expect(dialog.getByText(uncertainWarning)).toBeVisible();
  await failCreation(dialog, "2027-01-05");
  expect(new Set(sentKeys(api)).size).toBe(1);
});

test("depois da mudança de fuso, a repetição recusada é enviada com o fuso atual e outra chave", async () => {
  const api = formApi();
  api.set(create, networkFailure);
  await renderExpenses();
  const dialog = await openCreation();
  await failCreation(dialog, "2027-01-05");
  api.set(create, () => refusal(409, "time_zone_changed"));
  api.set(lists, () =>
    Response.json(expensesPage("planned", { time_zone: "America/Manaus" })),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Repetir tentativa" }));
  await dialog.findByText("O fuso do estabelecimento mudou");
  await screen.findByRole("list", { name: "Despesas previstas" });
  expect(
    dialog.queryByRole("button", { name: "Repetir tentativa" }),
  ).toBeNull();

  api.set(create, () => confirmation(plannedExpense, 201));
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  await dialog.findByText("Despesa cadastrada");
  expect(api.to(create)[2].body).toMatchObject({ time_zone: "America/Manaus" });
  expect(sentKeys(api)[2]).not.toBe(sentKeys(api)[0]);
});

test("descarta o rascunho incerto para cadastrar outra despesa", async () => {
  const api = formApi();
  api.set(create, networkFailure);
  await renderExpenses();
  let dialog = await openCreation();
  await failCreation(dialog, "2027-01-05");
  dialog = await reopenCreation(dialog);
  fireEvent.click(dialog.getByRole("button", { name: "Descartar" }));
  expect(dialog.queryByText(uncertainWarning)).toBeNull();
  expect(dialog.getByLabelText("Descrição")).toHaveValue("");
  expect(dialog.getByLabelText("Descrição")).toHaveFocus();
  expect(dialog.getByLabelText("Valor")).toHaveValue("");

  dialog = await reopenCreation(dialog);
  expect(dialog.queryByText(uncertainWarning)).toBeNull();
  await failCreation(dialog, "2027-01-05");
  const [first, second] = sentKeys(api);
  expect(second).not.toBe(first);
});

test("relê a lista do estado tentado ao fechar, mesmo com o rascunho alterado depois da falha", async () => {
  const api = formApi();
  // A server error may come after the expense was stored, even with a known code.
  api.set(create, () => refusal(500, "internal_error"));
  await renderExpenses();
  fireEvent.click(screen.getByRole("button", { name: "Canceladas" }));
  await screen.findByRole("list", { name: "Despesas canceladas" });
  const dialog = await openCreation();
  fill(dialog, { ...basics, "Data prevista": "2027-01-05" });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  await dialog.findByText("Não foi possível salvar a despesa");
  fill(dialog, { Valor: "1,00" });
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  await screen.findByRole("list", { name: "Despesas previstas" });
  expect(api.to(lists)).toHaveLength(3);
});

test("relê a lista ao fechar uma edição incerta e não mistura o rascunho com o cadastro", async () => {
  const api = formApi();
  api.set(edit, networkFailure);
  await renderExpenses();
  let dialog = await openForm("Editar: Aluguel fictício", "Editar despesa");
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await dialog.findByText("Não foi possível salvar a despesa");
  fill(dialog, { Valor: "1,00" });
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  await waitFor(() => expect(api.to(lists)).toHaveLength(2));
  await screen.findByRole("list", { name: "Despesas previstas" });
  dialog = await openCreation();
  expect(dialog.getByLabelText("Descrição")).toHaveValue("");
});

test("uma recusa conhecida não conserva o rascunho", async () => {
  const api = formApi();
  api.set(create, () => refusal(409, "operation_conflict"));
  await renderExpenses();
  let dialog = await openCreation();
  fill(dialog, { ...basics, "Data prevista": "2027-01-05" });
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  await dialog.findByText("Não foi possível salvar a despesa");
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  dialog = await openCreation();
  expect(dialog.getByLabelText("Descrição")).toHaveValue("");
  expect(api.to(lists)).toHaveLength(1);
});

test("confere a confirmação com o período escolhido e não oferece edição nas canceladas", async () => {
  const december = { start_date: "2026-12-01", end_date: "2026-12-31" };
  const api = formApi();
  api.set(lists, (_, url) => {
    const status = url.searchParams.get("status") as Expense["status"];
    return Response.json(
      expensesPage(
        status,
        url.searchParams.has("start_date") ? december : undefined,
      ),
    );
  });
  await renderExpenses();
  fireEvent.click(screen.getByRole("button", { name: "Canceladas" }));
  await screen.findByRole("list", { name: "Despesas canceladas" });
  expect(screen.queryByRole("button", { name: /^Editar/ })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Pagas" }));
  await screen.findByRole("list", { name: "Despesas pagas" });
  fireEvent.change(screen.getByLabelText("Data inicial"), {
    target: { value: december.start_date },
  });
  fireEvent.change(screen.getByLabelText("Data final"), {
    target: { value: december.end_date },
  });
  fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
  await screen.findByText("Período consultado: 01/12/2026 a 31/12/2026");

  for (const [date, outside] of [
    ["2027-01-01", true],
    ["2026-12-31", false],
  ] as const) {
    api.set(create, () =>
      confirmation({ ...paidExpense, paid_date: date }, 201),
    );
    const dialog = await openCreation();
    fill(dialog, basics);
    fireEvent.click(dialog.getByLabelText("Já foi paga"));
    fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
    await dialog.findByText("Despesa cadastrada");
    await screen.findByText("Período consultado: 01/12/2026 a 31/12/2026");
    expect(dialog.queryByText(/fora do período consultado/) !== null).toBe(
      outside,
    );
    fireEvent.click(dialog.getByRole("button", { name: "Fechar" }));
    await screen.findByRole("list", { name: "Despesas pagas" });
  }
});

test("confere a data paga com o período efetivo após a virada do mês", async () => {
  const api = formApi();
  const before = "2027-01-31";
  const after = "2027-02-01";
  api.set(lists, (_, url) =>
    Response.json(
      url.searchParams.get("status") === "planned"
        ? expensesPage("planned", { today: before })
        : expensesPage("paid", {
            today: after,
            start_date: after,
            end_date: after,
            expenses: [],
          }),
    ),
  );
  api.set(create, () =>
    confirmation(
      { ...paidExpense, planned_date: before, paid_date: before },
      201,
    ),
  );
  const now = vi.spyOn(Date, "now");
  now.mockReturnValue(Date.parse("2027-02-01T02:59:00Z"));
  await renderExpenses();
  const dialog = await openCreation();
  fill(dialog, basics);
  fireEvent.click(dialog.getByLabelText("Já foi paga"));
  expect(dialog.getByLabelText("Data do pagamento")).toHaveValue(before);

  now.mockReturnValue(Date.parse("2027-02-01T03:01:00Z"));
  fireEvent.click(dialog.getByRole("button", { name: "Cadastrar" }));
  await dialog.findByText("Despesa cadastrada");
  await screen.findByText("Período consultado: 01/02/2027 a 01/02/2027");
  expect(
    dialog.getByText(/Paga em 31\/01\/2027, fora do período consultado/),
  ).toBeVisible();
});

test("começa o pagamento no dia atual quando a página ficou aberta depois da meia-noite", async () => {
  formApi();
  const now = vi.spyOn(Date, "now");
  // 23:59 and 00:01 in São Paulo. The browser clock is in another year, but only its advance counts.
  now.mockReturnValue(Date.parse("2026-06-11T02:59:00Z"));
  await renderExpenses();
  now.mockReturnValue(Date.parse("2026-06-11T03:01:00Z"));
  const dialog = await openCreation();
  fireEvent.click(dialog.getByLabelText("Já foi paga"));
  expect(dialog.getByLabelText("Data do pagamento")).toHaveValue("2027-01-05");
});

test("relê as categorias quando a edição recebe uma categoria desativada", async () => {
  const api = formApi();
  api.set(edit, () =>
    refusal(400, "validation_failed", {
      field: "category_id",
      code: "category_unavailable",
      message: "Escolha uma categoria ativa.",
    }),
  );
  await renderExpenses();
  const dialog = await openForm("Editar: Aluguel fictício", "Editar despesa");
  fill(dialog, { Categoria: uniforms.id });
  api.set("GET /api/v1/expense-categories", () =>
    Response.json({
      categories: [rent, { ...uniforms, active: false }],
      can_write: true,
    }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByText("Escolha uma categoria ativa.")).toBeVisible();
  await waitFor(() =>
    expect(dialog.queryByRole("option", { name: "Uniformes" })).toBeNull(),
  );
});

test("espera as categorias antes de permitir o envio", async () => {
  const api = formApi();
  let answer: (response: Response) => void = () => {};
  api.set(
    "GET /api/v1/expense-categories",
    () => new Promise<Response>((resolve) => (answer = resolve)),
  );
  await renderExpenses();
  fireEvent.click(screen.getByRole("button", { name: "Nova despesa" }));
  const submit = await screen.findByRole("button", { name: "Cadastrar" });
  expect(submit).toBeDisabled();
  answer(Response.json({ categories: [rent], can_write: true }));
  await waitFor(() => expect(submit).toBeEnabled());
});
