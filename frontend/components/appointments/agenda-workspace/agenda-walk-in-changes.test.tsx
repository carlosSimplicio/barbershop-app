import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { AgendaWorkspace } from "./agenda-workspace";

const router = vi.hoisted(() => ({ replace: vi.fn() }));
const reload = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: () => ({ reload }),
}));

const date = "2027-01-04";
const timeZone = "America/Sao_Paulo";
const completion = {
  charged_amount_cents: 4000,
  payment_method: "pix",
  commission_amount_cents: 400,
  completed_at: `${date}T13:00:00Z`,
};
const walkIn = {
  id: "walk-in",
  professional_id: "professional",
  professional_name: "Lu",
  service_id: "service",
  service_name: "Corte",
  occurred_at: `${date}T13:00:00Z`,
  registered_at: `${date}T13:00:30Z`,
  version: "0",
  price_cents: 4000,
  completion,
};
const voided = {
  ...walkIn,
  version: "1",
  completion: { ...completion, voided_at: `${date}T14:00:00Z` },
};

type Reply = { body: unknown; status?: number };

afterEach(() => {
  vi.restoreAllMocks();
});

/** Serves the agenda with one walk-in and answers each POST with the next reply. */
function renderAgenda({
  item = walkIn,
  owner = true,
  canWrite = true,
  replies = [],
  history,
}: {
  item?: object;
  owner?: boolean;
  canWrite?: boolean;
  replies?: Reply[];
  history?: object[];
} = {}) {
  const posts: { path: string; body: unknown }[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
    const path = String(url);
    if (init?.method === "POST") {
      posts.push({ path, body: JSON.parse(String(init.body)) });
      const reply = replies[posts.length - 1];
      return json(reply.body, reply.status);
    }
    if (path.startsWith("/api/v1/appointments?"))
      return json({
        date,
        time_zone: timeZone,
        as_of: `${date}T15:00:00Z`,
        appointments: [],
        walk_ins: [item],
        has_more: false,
        limit: 20,
        offset: 0,
        can_write: canWrite,
      });
    if (history && path.startsWith("/api/v1/walk-ins/walk-in/history?"))
      return json({
        walk_in_id: "walk-in",
        time_zone: timeZone,
        limit: 20,
        offset: 0,
        has_more: false,
        items: history,
      });
    return json({ code: "internal_error" }, 503);
  });
  render(
    <AgendaWorkspace
      owner={owner}
      professionalId={owner ? undefined : "professional"}
    />,
  );
  return posts;
}

function confirmed(item: object): Reply {
  return { body: { walk_in: item, time_zone: timeZone } };
}

function refused(code: string, status: number): Reply {
  return { body: { code, message: "Recusa.", request_id: "test" }, status };
}

async function openAction(name: RegExp, title: string) {
  fireEvent.click(await screen.findByRole("button", { name }));
  const modal = within(screen.getByRole("dialog", { name: title }));
  return { modal, submit: modal.getByRole("button", { name: "Confirmar" }) };
}

function change(control: HTMLElement, value: string) {
  fireEvent.change(control, { target: { value } });
}

function rowActions() {
  return screen
    .getAllByRole("button", { name: /Cliente não identificado/ })
    .map((button) => button.textContent);
}

test.each([
  {
    scenario: "proprietário em registro válido",
    options: {},
    actions: ["Histórico", "Corrigir valor", "Anular"],
  },
  {
    scenario: "proprietário em registro anulado",
    options: { item: voided },
    actions: ["Histórico"],
  },
  {
    scenario: "proprietário em modo somente leitura",
    options: { canWrite: false },
    actions: ["Histórico"],
  },
  {
    scenario: "profissional",
    options: { owner: false },
    actions: ["Histórico"],
  },
])("oferece as ações de $scenario", async ({ options, actions }) => {
  renderAgenda(options);
  expect(await screen.findByText("Sem agendamento")).toBeVisible();
  expect(rowActions()).toEqual(actions);
});

test("corrige valor e pagamento e preserva os dados após uma falha", async () => {
  const posts = renderAgenda({
    replies: [
      refused("internal_error", 503),
      confirmed({
        ...walkIn,
        version: "1",
        completion: {
          ...completion,
          charged_amount_cents: 3500,
          payment_method: "cash",
          commission_amount_cents: 350,
        },
      }),
    ],
  });
  const { modal, submit } = await openAction(
    /Corrigir valor de/,
    "Corrigir valor do atendimento",
  );
  expect(modal.getByLabelText("Valor cobrado")).toHaveValue("40,00");
  change(modal.getByLabelText("Justificativa"), "Desconto combinado");
  // Nothing changed yet.
  expect(submit).toBeDisabled();
  change(modal.getByLabelText("Valor cobrado"), "35");
  change(modal.getByLabelText("Forma de pagamento"), "cash");
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível corrigir o atendimento."),
  ).toBeVisible();
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento corrigido")).toBeVisible();
  const attempt = {
    path: "/api/v1/walk-ins/walk-in/correction",
    body: {
      version: "0",
      charged_amount_cents: 3500,
      payment_method: "cash",
      reason: "Desconto combinado",
    },
  };
  expect(posts).toEqual([attempt, attempt]);
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText(/^Valor: R\$\s35,00 · Dinheiro$/)).toBeVisible();
  expect(screen.getByText(/^Preço do serviço: R\$\s40,00$/)).toBeVisible();
});

test("anula com justificativa e orienta a registrar novamente", async () => {
  const posts = renderAgenda({ replies: [confirmed(voided)] });
  const { modal, submit } = await openAction(
    /Anular atendimento de/,
    "Anular atendimento",
  );
  expect(
    modal.getByText(/não faz reembolso.*anule e registre novamente/),
  ).toBeVisible();
  expect(submit).toBeDisabled();
  change(modal.getByLabelText("Justificativa"), "Profissional errado");
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento anulado")).toBeVisible();
  expect(posts).toEqual([
    {
      path: "/api/v1/walk-ins/walk-in/void",
      body: { version: "0", reason: "Profissional errado" },
    },
  ]);
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText("Registro financeiro anulado")).toBeVisible();
  expect(rowActions()).toEqual(["Histórico"]);
});

test("recusa uma anulação confirmada sem a data da anulação", async () => {
  renderAgenda({ replies: [confirmed({ ...walkIn, version: "1" })] });
  const { modal, submit } = await openAction(
    /Anular atendimento de/,
    "Anular atendimento",
  );
  change(modal.getByLabelText("Justificativa"), "Engano");
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível anular o atendimento."),
  ).toBeVisible();
});

test.each([
  ["walk_in_changed", 409, "O atendimento mudou."],
  ["walk_in_not_found", 404, "O atendimento mudou."],
  ["read_only", 403, "Modo somente leitura"],
] as const)("bloqueia a anulação após %s", async (code, status, message) => {
  renderAgenda({ replies: [refused(code, status)] });
  const { modal, submit } = await openAction(
    /Anular atendimento de/,
    "Anular atendimento",
  );
  change(modal.getByLabelText("Justificativa"), "Engano");
  fireEvent.click(submit);
  expect(await modal.findByText(message)).toBeVisible();
  expect(submit).toBeDisabled();
});

test("mostra o registro inicial, a correção e a anulação no histórico", async () => {
  const receipt = (amount: number, method: string) => ({
    charged_amount_cents: amount,
    payment_method: method,
    commission_amount_cents: 0,
  });
  const owner = { source: "staff", role: "owner" };
  renderAgenda({
    owner: false,
    history: [
      {
        id: "walk-in",
        kind: "receipt_void",
        changed_at: `${date}T14:00:00Z`,
        actor: owner,
        reason: "Lançado por engano",
        receipt: receipt(3500, "cash"),
      },
      {
        id: "correction",
        kind: "receipt_correction",
        changed_at: `${date}T13:30:00Z`,
        actor: owner,
        reason: "Desconto",
        before: receipt(4000, "pix"),
        after: receipt(3500, "cash"),
      },
      {
        id: "walk-in",
        kind: "walk_in_registration",
        changed_at: `${date}T13:00:30Z`,
        actor: {
          source: "staff",
          role: "professional",
          professional_name: "Lu",
        },
      },
    ],
  });
  fireEvent.click(await screen.findByRole("button", { name: /Histórico de/ }));
  const modal = within(
    screen.getByRole("dialog", { name: "Histórico do atendimento" }),
  );
  expect(await modal.findByText("Registro financeiro anulado")).toBeVisible();
  const rows = modal.getAllByRole("listitem");
  expect(rows).toHaveLength(3);
  expect(rows[0]).toHaveTextContent(/R\$\s35,00 · Dinheiro.*engano/);
  expect(rows[1]).toHaveTextContent(/Antes · R\$\s40,00 · Pix/);
  expect(rows[2]).toHaveTextContent(
    /Atendimento registrado.*04\/01\/2027 às 10:00.*Lu/,
  );
});

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
