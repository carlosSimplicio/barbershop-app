import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import type { ExpenseCategory } from "@/lib/finance/expenses";

import {
  expensesPage,
  fakeExpensesApi,
  oldCategory,
  refusal,
  renderExpenses,
  rent,
  uniforms,
} from "./expenses.test-support";

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));
vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: vi.fn(),
}));

const collection = "/api/v1/expense-categories";
const path = `${collection}/${uniforms.id}`;

function categoriesApi(
  categories: ExpenseCategory[] = [rent, oldCategory, uniforms],
  canWrite = true,
) {
  return fakeExpensesApi({
    [`GET ${collection}`]: () =>
      Response.json({ categories, can_write: canWrite }),
  });
}

async function openCategories() {
  await renderExpenses();
  fireEvent.click(screen.getByRole("button", { name: "Categorias" }));
  const dialog = within(
    await screen.findByRole("dialog", { name: "Categorias de despesas" }),
  );
  await dialog.findByRole("list", { name: "Categorias personalizadas" });
  return dialog;
}

beforeEach(() => {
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
});

afterEach(() => {
  replace.mockReset();
  vi.restoreAllMocks();
});

test("mostra as categorias padrão sem ações e as personalizadas com ações conforme o estado", async () => {
  categoriesApi();
  const dialog = await openCategories();
  const defaults = within(
    dialog.getByRole("list", { name: "Categorias padrão" }),
  );
  expect(defaults.getByText("Aluguel")).toBeVisible();
  expect(defaults.queryByRole("button")).toBeNull();
  expect(
    dialog.getByRole("button", { name: "Renomear Uniformes" }),
  ).toBeEnabled();
  expect(
    dialog.getByRole("button", { name: "Desativar Uniformes" }),
  ).toBeEnabled();
  expect(dialog.getByRole("button", { name: "Reativar Antiga" })).toBeEnabled();
  const trigger = screen.getByRole("button", { name: "Categorias" });
  fireEvent.click(dialog.getByRole("button", { name: "Fechar" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(trigger).toHaveFocus();
});

test("cria uma categoria, limpa o campo e atualiza a lista de despesas", async () => {
  const api = categoriesApi();
  const dialog = await openCategories();
  const name = dialog.getByLabelText("Nova categoria");
  const add = dialog.getByRole("button", { name: "Adicionar" });
  fireEvent.click(add);
  expect(
    dialog.getByText("Informe um nome com até 60 caracteres."),
  ).toBeVisible();
  expect(api.to(`POST ${collection}`)).toHaveLength(0);

  const created = { ...uniforms, id: crypto.randomUUID(), name: "Café" };
  api.set(`POST ${collection}`, () => Response.json(created, { status: 201 }));
  fireEvent.change(name, { target: { value: " Café " } });
  fireEvent.click(add);
  expect(
    await dialog.findByRole("button", { name: "Renomear Café" }),
  ).toBeVisible();
  expect(api.to(`POST ${collection}`)[0].body).toEqual({ name: "Café" });
  expect(name).toHaveValue("");
  expect(dialog.getByText("Categoria criada")).toBeVisible();
  await waitFor(() => expect(name).toHaveFocus());
  await waitFor(() => expect(api.to("GET /api/v1/expenses")).toHaveLength(2));
});

test("mostra nome repetido no campo, preserva o texto e permite corrigir", async () => {
  const api = categoriesApi();
  const dialog = await openCategories();
  const repeated = "Já existe uma categoria com este nome.";
  const unavailable = () =>
    refusal(409, "category_name_unavailable", {
      field: "name",
      code: "category_name_unavailable",
      message: repeated,
    });
  api.set(`POST ${collection}`, unavailable);
  const name = dialog.getByLabelText("Nova categoria");
  fireEvent.change(name, { target: { value: "aluguel" } });
  fireEvent.click(dialog.getByRole("button", { name: "Adicionar" }));
  expect(await dialog.findByText(repeated)).toBeVisible();
  expect(name).toHaveValue("aluguel");
  expect(name).toHaveAccessibleDescription(repeated);
  expect(api.to("GET /api/v1/expenses")).toHaveLength(1);
  fireEvent.change(name, { target: { value: "aluguel 2" } });
  expect(dialog.queryByText(repeated)).toBeNull();

  api.set(`PATCH ${path}`, unavailable);
  fireEvent.click(dialog.getByRole("button", { name: "Renomear Uniformes" }));
  const rename = dialog.getByLabelText("Novo nome de Uniformes");
  fireEvent.change(rename, { target: { value: "Aluguel" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByText(repeated)).toBeVisible();
  expect(rename).toHaveValue("Aluguel");
});

test("renomeia, desativa e reativa uma categoria", async () => {
  const api = categoriesApi();
  const dialog = await openCategories();
  fireEvent.click(dialog.getByRole("button", { name: "Renomear Uniformes" }));
  const rename = dialog.getByLabelText("Novo nome de Uniformes");
  expect(rename).toHaveValue("Uniformes");
  expect(rename).toHaveFocus();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(
    dialog.getByRole("button", { name: "Renomear Uniformes" }),
  ).toHaveFocus();

  api.set(`PATCH ${path}`, (body) =>
    Response.json({ ...uniforms, name: "Fardamento", ...(body as object) }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Renomear Uniformes" }));
  fireEvent.change(dialog.getByLabelText("Novo nome de Uniformes"), {
    target: { value: "Fardamento" },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await waitFor(() =>
    expect(
      dialog.getByRole("button", { name: "Renomear Fardamento" }),
    ).toHaveFocus(),
  );

  fireEvent.click(dialog.getByRole("button", { name: "Desativar Fardamento" }));
  await waitFor(() =>
    expect(
      dialog.getByRole("button", { name: "Reativar Fardamento" }),
    ).toHaveFocus(),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Reativar Fardamento" }));
  await dialog.findByRole("button", { name: "Desativar Fardamento" });
  expect(api.to(`PATCH ${path}`).map((call) => call.body)).toEqual([
    { name: "Fardamento" },
    { active: false },
    { active: true },
  ]);
  await waitFor(() => expect(api.to("GET /api/v1/expenses")).toHaveLength(4));
});

test("permite tentar novamente após falhas de leitura e de escrita", async () => {
  const api = categoriesApi();
  api.set(`GET ${collection}`, () => new Response(null, { status: 503 }));
  await renderExpenses();
  fireEvent.click(screen.getByRole("button", { name: "Categorias" }));
  const dialog = within(await screen.findByRole("dialog"));
  await dialog.findByText("Não foi possível consultar as categorias");
  api.set(`GET ${collection}`, () =>
    Response.json({ categories: [rent, uniforms], can_write: true }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Tentar novamente" }));
  await dialog.findByText("Uniformes");

  api.set(`PATCH ${path}`, () => Promise.reject(new TypeError("network")));
  fireEvent.click(dialog.getByRole("button", { name: "Desativar Uniformes" }));
  expect(
    await dialog.findByText("Não foi possível alterar a categoria"),
  ).toBeVisible();
  api.set(`PATCH ${path}`, () => Response.json({ ...uniforms, active: false }));
  fireEvent.click(dialog.getByRole("button", { name: "Desativar Uniformes" }));
  await dialog.findByRole("button", { name: "Reativar Uniformes" });
  expect(dialog.queryByText("Não foi possível alterar a categoria")).toBeNull();
});

test("bloqueia as ações em modo somente leitura, inclusive quando o acesso expira durante o uso", async () => {
  const api = categoriesApi();
  const dialog = await openCategories();
  api.set(`PATCH ${path}`, () => refusal(403, "read_only"));
  fireEvent.click(dialog.getByRole("button", { name: "Desativar Uniformes" }));
  expect(await dialog.findByText("Modo somente leitura")).toBeVisible();
  for (const name of [
    "Adicionar",
    "Renomear Uniformes",
    "Desativar Uniformes",
    "Reativar Antiga",
  ])
    expect(dialog.getByRole("button", { name })).toBeDisabled();
  expect(dialog.getByRole("button", { name: "Fechar" })).toBeEnabled();
});

test("abre as categorias para consulta com o acesso expirado", async () => {
  const api = categoriesApi([rent, uniforms], false);
  api.set("GET /api/v1/expenses", () =>
    Response.json(expensesPage("planned", { can_write: false })),
  );
  const dialog = await openCategories();
  expect(
    dialog.getByRole("button", { name: "Desativar Uniformes" }),
  ).toBeDisabled();
});

test("segue o tratamento de sessão das demais mutações", async () => {
  const api = categoriesApi();
  const dialog = await openCategories();
  api.set(`PATCH ${path}`, () => refusal(403, "password_change_required"));
  fireEvent.click(dialog.getByRole("button", { name: "Desativar Uniformes" }));
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/testes"));
  expect(screen.queryByRole("dialog")).toBeNull();
});

test("um nome recusado em uma linha não desvia o foco da ação em outra", async () => {
  // The edited row comes after the other one, so its effect runs last.
  const api = categoriesApi([rent, oldCategory, uniforms]);
  const oldPath = `${collection}/${oldCategory.id}`;
  api.set(`PATCH ${oldPath}`, () =>
    Response.json({ ...oldCategory, active: true }),
  );
  const dialog = await openCategories();
  fireEvent.click(dialog.getByRole("button", { name: "Renomear Uniformes" }));
  fireEvent.change(dialog.getByLabelText("Novo nome de Uniformes"), {
    target: { value: " " },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(
    dialog.getByText("Informe um nome com até 60 caracteres."),
  ).toBeVisible();
  fireEvent.click(dialog.getByRole("button", { name: "Reativar Antiga" }));
  await waitFor(() =>
    expect(
      dialog.getByRole("button", { name: "Desativar Antiga" }),
    ).toHaveFocus(),
  );
});

test("envia uma vez, bloqueia os controles e retira o conteúdo se a sessão expirar", async () => {
  const api = categoriesApi();
  let answer: (response: Response) => void = () => {};
  api.set(
    `PATCH ${path}`,
    () => new Promise<Response>((resolve) => (answer = resolve)),
  );
  const dialog = await openCategories();
  const toggle = dialog.getByRole("button", { name: "Desativar Uniformes" });
  fireEvent.click(toggle);
  fireEvent.click(toggle);
  for (const name of [
    "Fechar",
    "Fechar modal",
    "Adicionar",
    "Reativar Antiga",
    "Desativar Uniformes",
  ])
    expect(dialog.getByRole("button", { name })).toBeDisabled();
  await waitFor(() => expect(api.to(`PATCH ${path}`)).toHaveLength(1));
  answer(refusal(401, "authentication_required"));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.queryByRole("heading", { name: "Despesas" })).toBeNull();
  expect(replace).not.toHaveBeenCalled();
});

test("não aceita a resposta de outra categoria", async () => {
  const api = categoriesApi();
  api.set(`PATCH ${path}`, () => Response.json(oldCategory));
  const dialog = await openCategories();
  fireEvent.click(dialog.getByRole("button", { name: "Desativar Uniformes" }));
  expect(
    await dialog.findByText("Não foi possível alterar a categoria"),
  ).toBeVisible();
  expect(api.to("GET /api/v1/expenses")).toHaveLength(1);
});
