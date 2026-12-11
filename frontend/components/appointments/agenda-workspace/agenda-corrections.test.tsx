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
const scheduled = {
  id: "appointment",
  professional_id: "professional",
  professional_name: "Lu",
  service_id: "service",
  service_name: "Corte",
  client_name: "Cliente fictício",
  starts_at: `${date}T12:00:00Z`,
  ends_at: `${date}T12:30:00Z`,
  state: "scheduled",
  version: "1",
  price_cents: 1200,
};
const completion = {
  charged_amount_cents: 1200,
  payment_method: "pix",
  commission_amount_cents: 120,
  completed_at: `${date}T12:30:00Z`,
};
const completed = { ...scheduled, state: "completed", completion };
const voided = {
  ...completed,
  version: "2",
  completion: { ...completion, voided_at: `${date}T13:00:00Z` },
};

type Reply = { body: unknown; status?: number };

afterEach(() => {
  vi.restoreAllMocks();
});

/** Serves the agenda with one reservation and answers each POST with the next reply. */
function renderAgenda(appointment: object, replies: Reply[] = []) {
  const posts: { path: string; body: unknown }[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
    const path = String(url);
    if (init?.method === "POST") {
      posts.push({
        path: path.replace("/api/v1/appointments/appointment/", ""),
        body: JSON.parse(String(init.body)),
      });
      const reply = replies[posts.length - 1];
      return json(reply.body, reply.status);
    }
    if (path.startsWith("/api/v1/appointments?"))
      return json({
        date,
        time_zone: timeZone,
        as_of: `${date}T13:00:00Z`,
        appointments: [appointment],
        has_more: false,
        limit: 20,
        offset: 0,
        can_write: true,
      });
    return json(
      { code: "internal_error", message: "Erro.", request_id: "test" },
      503,
    );
  });
  render(<AgendaWorkspace owner />);
  return posts;
}

function confirmed(appointment: object): Reply {
  return {
    body: {
      appointment,
      time_zone: timeZone,
      terms: { price_cents: 1200, duration_minutes: 30 },
    },
  };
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
    .getAllByRole("button", { name: /Cliente fictício/ })
    .map((button) => button.textContent);
}

test("proprietário conclui com outro valor e vê o preço da reserva na lista", async () => {
  const posts = renderAgenda(scheduled, [
    confirmed({
      ...completed,
      version: "2",
      completion: {
        ...completion,
        charged_amount_cents: 950,
        payment_method: "cash",
      },
    }),
  ]);
  const { modal, submit } = await openAction(
    /Concluir atendimento/,
    "Concluir atendimento",
  );
  const amount = modal.getByLabelText("Valor cobrado");
  expect(amount).toHaveValue("12,00");
  change(modal.getByLabelText("Forma de pagamento"), "cash");
  expect(submit).toBeEnabled();
  change(amount, "9,555");
  expect(amount).toBeInvalid();
  expect(submit).toBeDisabled();
  change(amount, "9,5");
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento concluído")).toBeVisible();
  expect(posts).toEqual([
    {
      path: "completion",
      body: {
        version: "1",
        charged_amount_cents: 950,
        payment_method: "cash",
      },
    },
  ]);
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText(/^Valor: R\$\s9,50 · Dinheiro$/)).toBeVisible();
  expect(screen.getByText(/^Preço da reserva: R\$\s12,00$/)).toBeVisible();
});

test("omite o valor inalterado e deixa de enviar o pagamento quando o valor passa a zero", async () => {
  const free = { ...completion, charged_amount_cents: 0 };
  const posts = renderAgenda(scheduled, [
    refused("internal_error", 503),
    confirmed({
      ...completed,
      completion: {
        ...free,
        payment_method: undefined,
        commission_amount_cents: 0,
      },
    }),
  ]);
  const { modal, submit } = await openAction(
    /Concluir atendimento/,
    "Concluir atendimento",
  );
  change(modal.getByLabelText("Forma de pagamento"), "pix");
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível concluir o atendimento."),
  ).toBeVisible();
  change(modal.getByLabelText("Valor cobrado"), "0");
  expect(modal.queryByLabelText("Forma de pagamento")).not.toBeInTheDocument();
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento concluído")).toBeVisible();
  expect(posts.map((post) => post.body)).toEqual([
    { version: "1", payment_method: "pix" },
    { version: "1", charged_amount_cents: 0 },
  ]);
});

test("corrige valor e pagamento com justificativa e preserva os dados após uma falha", async () => {
  const posts = renderAgenda(completed, [
    refused("internal_error", 503),
    confirmed({
      ...completed,
      version: "2",
      completion: {
        ...completion,
        payment_method: "card",
      },
    }),
  ]);
  const { modal, submit } = await openAction(
    /Corrigir valor de/,
    "Corrigir valor do atendimento",
  );
  expect(modal.getByLabelText("Valor cobrado")).toHaveValue("12,00");
  expect(modal.getByLabelText("Forma de pagamento")).toHaveValue("pix");
  change(modal.getByLabelText("Justificativa"), "Pago no cartão");
  // Nothing changed yet.
  expect(submit).toBeDisabled();
  change(modal.getByLabelText("Forma de pagamento"), "card");
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível corrigir o atendimento."),
  ).toBeVisible();
  expect(modal.getByLabelText("Justificativa")).toHaveValue("Pago no cartão");
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento corrigido")).toBeVisible();
  const attempt = {
    path: "completion-correction",
    body: {
      version: "1",
      charged_amount_cents: 1200,
      payment_method: "card",
      reason: "Pago no cartão",
    },
  };
  expect(posts).toEqual([attempt, attempt]);
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText(/^Valor: R\$\s12,00 · Cartão$/)).toBeVisible();
});

test("anula o registro e mantém apenas a correção de estado", async () => {
  const posts = renderAgenda(completed, [confirmed(voided)]);
  const { modal, submit } = await openAction(
    /Anular registro de/,
    "Anular registro financeiro",
  );
  expect(modal.getByText(/não faz reembolso/)).toBeVisible();
  expect(submit).toBeDisabled();
  change(modal.getByLabelText("Justificativa"), "Lançado por engano");
  fireEvent.click(submit);
  expect(await modal.findByText("Registro anulado")).toBeVisible();
  expect(posts).toEqual([
    {
      path: "completion-void",
      body: { version: "1", reason: "Lançado por engano" },
    },
  ]);
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText("Registro financeiro anulado")).toBeVisible();
  expect(
    screen.getByText(/^Valor desconsiderado: R\$\s12,00 · Pix$/),
  ).toBeVisible();
  expect(
    screen.getByText(/^Comissão desconsiderada: R\$\s1,20$/),
  ).toBeVisible();
  expect(screen.getByText("Concluído")).toBeVisible();
  expect(rowActions()).toEqual(["Histórico", "Corrigir estado"]);
});

test("recusa uma anulação confirmada sem a data da anulação", async () => {
  renderAgenda(completed, [confirmed({ ...completed, version: "2" })]);
  const { modal, submit } = await openAction(
    /Anular registro de/,
    "Anular registro financeiro",
  );
  change(modal.getByLabelText("Justificativa"), "Lançado por engano");
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível anular o registro."),
  ).toBeVisible();
});

test.each([
  { scenario: "válido", appointment: completed, warns: true },
  { scenario: "já anulado", appointment: voided, warns: false },
])(
  "retira de concluído uma reserva com registro $scenario",
  async ({ appointment, warns }) => {
    const posts = renderAgenda(appointment, [
      confirmed({ ...scheduled, state: "no_show", version: "3" }),
    ]);
    const { modal, submit } = await openAction(
      /Corrigir estado de/,
      "Corrigir estado do agendamento",
    );
    const target = modal.getByLabelText("Novo estado");
    expect(
      within(target)
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual(["Selecione", "Cancelado", "Não compareceu"]);
    change(target, "no_show");
    expect(modal.queryAllByText(/será anulado/)).toHaveLength(warns ? 1 : 0);
    expect(modal.queryByLabelText("Valor cobrado")).not.toBeInTheDocument();
    change(modal.getByLabelText("Justificativa"), "Cliente faltou");
    fireEvent.click(submit);
    expect(await modal.findByText("Estado corrigido")).toBeVisible();
    expect(posts[0].body).toEqual({
      version: appointment.version,
      target_state: "no_show",
      reason: "Cliente faltou",
    });
    fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
    expect(screen.getByText("Não compareceu")).toBeVisible();
    expect(screen.queryByText(/^Valor/)).not.toBeInTheDocument();
  },
);

test("corrige uma falta para concluído com valor e forma de pagamento", async () => {
  const posts = renderAgenda({ ...scheduled, state: "no_show" }, [
    confirmed({
      ...completed,
      version: "2",
      completion: { ...completion, charged_amount_cents: 1500 },
    }),
  ]);
  const { modal, submit } = await openAction(
    /Corrigir estado de/,
    "Corrigir estado do agendamento",
  );
  change(modal.getByLabelText("Novo estado"), "completed");
  change(modal.getByLabelText("Justificativa"), "Cliente compareceu");
  expect(submit).toBeDisabled();
  change(modal.getByLabelText("Valor cobrado"), "15");
  change(modal.getByLabelText("Forma de pagamento"), "pix");
  fireEvent.click(submit);
  expect(await modal.findByText("Estado corrigido")).toBeVisible();
  expect(posts).toEqual([
    {
      path: "state-correction",
      body: {
        version: "1",
        target_state: "completed",
        charged_amount_cents: 1500,
        payment_method: "pix",
        reason: "Cliente compareceu",
      },
    },
  ]);
});

test.each([
  ["appointment_changed", 409, "O agendamento mudou."],
  ["read_only", 403, "Modo somente leitura"],
] as const)(
  "bloqueia a correção após a recusa %s",
  async (code, status, message) => {
    renderAgenda(completed, [refused(code, status)]);
    const { modal, submit } = await openAction(
      /Corrigir valor de/,
      "Corrigir valor do atendimento",
    );
    change(modal.getByLabelText("Valor cobrado"), "10");
    change(modal.getByLabelText("Justificativa"), "Desconto");
    fireEvent.click(submit);
    expect(await modal.findByText(message)).toBeVisible();
    expect(submit).toBeDisabled();
  },
);

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
