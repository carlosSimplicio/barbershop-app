import { act, fireEvent, render, screen, within } from "@testing-library/react";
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
const appointment = {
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
const agenda = {
  date,
  time_zone: timeZone,
  as_of: `${date}T11:59:59Z`,
  appointments: [appointment],
  has_more: false,
  limit: 20,
  offset: 0,
  can_write: true,
};

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

test("exige justificativa e mantém a reserva na Agenda depois do cancelamento confirmado", async () => {
  const attempts: unknown[] = [];
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (_, init) => {
      if (init?.method === "POST") {
        attempts.push(JSON.parse(String(init.body)));
        if (attempts.length === 1)
          return json(
            { code: "internal_error", request_id: "test", message: "Erro." },
            503,
          );
        return json({
          appointment: { ...appointment, state: "canceled", version: "2" },
          time_zone: timeZone,
          terms: { price_cents: 1200, duration_minutes: 30 },
        });
      }
      return json(agenda);
    });
  render(<AgendaWorkspace owner={false} professionalId="professional" />);

  fireEvent.click(
    await screen.findByRole("button", {
      name: /Cancelar agendamento de Cliente fictício/,
    }),
  );
  const modal = within(
    screen.getByRole("dialog", { name: "Cancelar agendamento" }),
  );
  const submit = modal.getByRole("button", { name: "Confirmar" });
  expect(submit).toBeDisabled();
  const reason = modal.getByLabelText("Justificativa");
  fireEvent.change(reason, {
    target: { value: "Pedido recebido pela equipe" },
  });
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível cancelar o agendamento."),
  ).toBeInTheDocument();
  expect(reason).toHaveValue("Pedido recebido pela equipe");
  fireEvent.click(submit);
  expect(await modal.findByText("Agendamento cancelado")).toBeInTheDocument();
  expect(attempts).toEqual([
    { version: "1", reason: "Pedido recebido pela equipe" },
    { version: "1", reason: "Pedido recebido pela equipe" },
  ]);
  expect(
    fetcher.mock.calls.filter(([url]) =>
      String(url).endsWith("/appointment/cancellation"),
    ),
  ).toHaveLength(2);
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText("Cliente fictício")).toBeInTheDocument();
  expect(screen.getByText("Cancelado")).toBeInTheDocument();
});

test("libera o não comparecimento quando chega o início e aplica o estado confirmado", async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date(`${date}T13:00:00Z`));
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(json(agenda))
    .mockResolvedValueOnce(
      json({
        appointment: { ...appointment, state: "no_show", version: "2" },
        time_zone: timeZone,
        terms: { price_cents: 1200, duration_minutes: 30 },
      }),
    );
  await act(async () => {
    render(<AgendaWorkspace owner={false} professionalId="professional" />);
  });
  expect(screen.getByText(appointment.client_name)).toBeVisible();
  const action = { name: /Não compareceu.*Cliente fictício/ };
  expect(screen.queryByRole("button", action)).not.toBeInTheDocument();
  await act(() => vi.advanceTimersByTimeAsync(1000));
  fireEvent.click(screen.getByRole("button", action));
  const modal = within(
    screen.getByRole("dialog", { name: "Registrar não comparecimento" }),
  );
  expect(modal.queryByLabelText("Justificativa")).not.toBeInTheDocument();
  await act(async () => {
    fireEvent.click(modal.getByRole("button", { name: "Confirmar" }));
  });
  expect(modal.getByText("Não comparecimento registrado")).toBeVisible();
  expect(fetcher).toHaveBeenLastCalledWith(
    "/api/v1/appointments/appointment/no-show",
    expect.objectContaining({ method: "POST", body: '{"version":"1"}' }),
  );
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText("Não compareceu")).toBeVisible();
  expect(screen.queryByRole("button", action)).not.toBeInTheDocument();
});

const startedAgenda = { ...agenda, as_of: appointment.starts_at };
const completeAction = { name: /Concluir atendimento de Cliente fictício/ };

async function openCompletion() {
  fireEvent.click(await screen.findByRole("button", completeAction));
  return within(screen.getByRole("dialog", { name: "Concluir atendimento" }));
}

function completedBooking(
  priceCents: number,
  payment?: { payment_method: string },
) {
  return {
    appointment: {
      ...appointment,
      price_cents: priceCents,
      state: "completed",
      version: "2",
      completion: {
        charged_amount_cents: priceCents,
        ...payment,
        commission_amount_cents: 0,
        completed_at: `${date}T12:00:00Z`,
      },
    },
    time_zone: timeZone,
    terms: { price_cents: priceCents, duration_minutes: 30 },
  };
}

function refusal(code: string) {
  return { code, message: "Recusa.", request_id: "test" };
}

test("conclui um atendimento pago e preserva a forma escolhida após uma falha", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(json(startedAgenda))
    .mockResolvedValueOnce(json(refusal("internal_error"), 503))
    .mockResolvedValueOnce(
      json(completedBooking(1200, { payment_method: "card" })),
    );
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  const modal = await openCompletion();
  expect(modal.getByText(/R\$\s12,00/)).toBeVisible();
  const submit = modal.getByRole("button", { name: "Confirmar" });
  const payment = modal.getByLabelText("Forma de pagamento");
  expect(payment).toHaveValue("");
  expect(submit).toBeDisabled();
  fireEvent.change(payment, { target: { value: "card" } });
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível concluir o atendimento."),
  ).toBeVisible();
  expect(payment).toHaveValue("card");
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento concluído")).toBeVisible();
  const attempts = fetcher.mock.calls.filter(([url]) =>
    String(url).endsWith("/appointment/completion"),
  );
  expect(attempts.map(([, init]) => JSON.parse(String(init?.body)))).toEqual([
    { version: "1", payment_method: "card" },
    { version: "1", payment_method: "card" },
  ]);
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText("Concluído")).toBeVisible();
  expect(screen.getByText(/R\$\s12,00 · Cartão/)).toBeVisible();
  expect(screen.getByText(/Comissão: R\$\s0,00/)).toBeVisible();
  expect(screen.queryByRole("button", completeAction)).not.toBeInTheDocument();
});

test("conclui um atendimento gratuito sem pedir forma de pagamento", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(
      json({
        ...startedAgenda,
        appointments: [{ ...appointment, price_cents: 0 }],
      }),
    )
    .mockResolvedValueOnce(json(completedBooking(0)));
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  const modal = await openCompletion();
  expect(modal.getByText(/Atendimento gratuito/)).toBeVisible();
  expect(modal.queryByLabelText("Forma de pagamento")).not.toBeInTheDocument();
  fireEvent.click(modal.getByRole("button", { name: "Confirmar" }));
  expect(await modal.findByText("Atendimento concluído")).toBeVisible();
  expect(fetcher).toHaveBeenLastCalledWith(
    "/api/v1/appointments/appointment/completion",
    expect.objectContaining({ method: "POST", body: '{"version":"1"}' }),
  );
});

test.each([
  { scenario: "sem registro financeiro", priceCents: 1200 },
  { scenario: "com outro valor", priceCents: 1300, paymentMethod: "pix" },
  {
    scenario: "com outra forma de pagamento",
    priceCents: 1200,
    paymentMethod: "card",
  },
])(
  "recusa uma confirmação de conclusão $scenario",
  async ({ priceCents, paymentMethod }) => {
    const booking = completedBooking(
      priceCents,
      paymentMethod ? { payment_method: paymentMethod } : undefined,
    );
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(json(startedAgenda))
      .mockResolvedValueOnce(
        json({
          ...booking,
          appointment: {
            ...booking.appointment,
            completion: paymentMethod
              ? booking.appointment.completion
              : undefined,
          },
        }),
      );
    render(<AgendaWorkspace owner={false} professionalId="professional" />);
    const modal = await openCompletion();
    const payment = modal.getByLabelText("Forma de pagamento");
    fireEvent.change(payment, { target: { value: "pix" } });
    fireEvent.click(modal.getByRole("button", { name: "Confirmar" }));
    expect(
      await modal.findByText("Não foi possível concluir o atendimento."),
    ).toBeVisible();
    expect(payment).toHaveValue("pix");
    expect(screen.getByText("Agendado")).toBeVisible();
  },
);

test("libera a conclusão somente a partir do início", async () => {
  vi.useFakeTimers();
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(json(agenda));
  await act(async () => {
    render(<AgendaWorkspace owner={false} professionalId="professional" />);
  });
  expect(screen.getByText(appointment.client_name)).toBeVisible();
  expect(screen.queryByRole("button", completeAction)).not.toBeInTheDocument();
  await act(() => vi.advanceTimersByTimeAsync(1000));
  expect(screen.getByRole("button", completeAction)).toBeEnabled();
});

test("orienta a atualizar a Agenda quando a reserva muda antes da conclusão", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(json(startedAgenda))
    .mockResolvedValueOnce(json(refusal("appointment_changed"), 409))
    .mockResolvedValueOnce(
      json({
        ...startedAgenda,
        appointments: [{ ...appointment, state: "canceled", version: "2" }],
      }),
    );
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  const modal = await openCompletion();
  fireEvent.change(modal.getByLabelText("Forma de pagamento"), {
    target: { value: "pix" },
  });
  fireEvent.click(modal.getByRole("button", { name: "Confirmar" }));
  expect(await modal.findByText("O agendamento mudou.")).toBeVisible();
  expect(modal.getByRole("button", { name: "Confirmar" })).toBeDisabled();
  fireEvent.click(modal.getByRole("button", { name: "Atualizar agenda" }));
  expect(await screen.findByText("Cancelado")).toBeVisible();
  expect(fetcher).toHaveBeenCalledTimes(3);
});

test("bloqueia a conclusão quando o acesso expira durante o envio", async () => {
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(json(startedAgenda))
    .mockResolvedValueOnce(json(refusal("read_only"), 403));
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  const modal = await openCompletion();
  fireEvent.change(modal.getByLabelText("Forma de pagamento"), {
    target: { value: "cash" },
  });
  fireEvent.click(modal.getByRole("button", { name: "Confirmar" }));
  expect(await modal.findByText("Modo somente leitura")).toBeVisible();
  expect(modal.getByRole("button", { name: "Confirmar" })).toBeDisabled();
  fireEvent.click(modal.getByRole("button", { name: "Voltar" }));
  expect(screen.queryByRole("button", completeAction)).not.toBeInTheDocument();
});

test("mantém a lista e não oferece conclusão quando a API anterior omite o preço", async () => {
  const legacy: Partial<typeof appointment> = { ...appointment };
  delete legacy.price_cents;
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
    json({
      ...startedAgenda,
      appointments: [
        legacy,
        { ...legacy, id: "legacy-completed", state: "completed" },
      ],
    }),
  );
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  expect(
    await screen.findByRole("button", { name: /Não compareceu/ }),
  ).toBeVisible();
  expect(screen.queryByRole("button", completeAction)).not.toBeInTheDocument();
  expect(screen.getByText("Concluído")).toBeVisible();
});

const completedAppointment = {
  ...appointment,
  price_cents: 4590,
  state: "completed",
  version: "2",
  completion: {
    charged_amount_cents: 4590,
    payment_method: "cash",
    commission_amount_cents: 1148,
    completed_at: `${date}T12:30:00Z`,
  },
};

test.each([
  {
    role: "proprietário",
    owner: true,
    canWrite: true,
    actions: ["Histórico", "Corrigir valor", "Anular", "Corrigir estado"],
  },
  {
    role: "proprietário em modo somente leitura",
    owner: true,
    canWrite: false,
  },
  { role: "profissional", owner: false, canWrite: true },
  {
    role: "profissional em modo somente leitura",
    owner: false,
    canWrite: false,
  },
])(
  "mostra valor, pagamento e comissão da reserva concluída ao $role",
  async ({ owner, canWrite, actions = ["Histórico"] }) => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (url) =>
      String(url).startsWith("/api/v1/appointments?")
        ? json({
            ...startedAgenda,
            can_write: canWrite,
            appointments: [
              completedAppointment,
              { ...appointment, id: "scheduled", client_name: "Outro cliente" },
            ],
          })
        : json(refusal("internal_error"), 503),
    );
    render(
      <AgendaWorkspace
        owner={owner}
        professionalId={owner ? undefined : "professional"}
      />,
    );
    expect(await screen.findByText(/R\$\s45,90 · Dinheiro/)).toBeVisible();
    expect(screen.getByText(/Comissão: R\$\s11,48/)).toBeVisible();
    // Only the completed reservation shows financial data.
    expect(screen.getAllByText(/R\$/)).toHaveLength(2);
    expect(
      screen
        .getAllByRole("button", { name: /Cliente fictício/ })
        .map((button) => button.textContent),
    ).toEqual(actions);
  },
);

test("mostra valores zerados sem forma de pagamento no atendimento gratuito", async () => {
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
    json({
      ...startedAgenda,
      appointments: [completedBooking(0).appointment],
    }),
  );
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  expect(await screen.findByText(/^Valor: R\$\s0,00$/)).toBeVisible();
  expect(screen.getByText(/^Comissão: R\$\s0,00$/)).toBeVisible();
  expect(screen.queryByText(/Pix|Cartão|Dinheiro/)).not.toBeInTheDocument();
});

test.each([
  { charged_amount_cents: 10.5 },
  { voided_at: "ontem" },
  { commission_amount_cents: -1 },
  { commission_amount_cents: 4591 },
  { payment_method: undefined },
  { payment_method: "check" },
  { completed_at: "ontem" },
])("recusa dados financeiros fora do contrato: %o", async (invalid) => {
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
    json({
      ...startedAgenda,
      appointments: [
        {
          ...completedAppointment,
          completion: { ...completedAppointment.completion, ...invalid },
        },
      ],
    }),
  );
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  expect(
    await screen.findByRole("button", { name: "Tentar novamente" }),
  ).toBeVisible();
  expect(screen.queryByText("Cliente fictício")).not.toBeInTheDocument();
});

test.each([
  { ...completedAppointment, state: "scheduled" },
  { ...completedAppointment, completion: undefined },
  completedBooking(0, { payment_method: "pix" }).appointment,
])("recusa reserva com conclusão inconsistente: %o", async (item) => {
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
    json({ ...startedAgenda, appointments: [item] }),
  );
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  expect(
    await screen.findByRole("button", { name: "Tentar novamente" }),
  ).toBeVisible();
});

test("mantém a reserva iniciada consultável sem liberar o registro de falta em modo somente leitura", async () => {
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(
    json({ ...agenda, as_of: appointment.ends_at, can_write: false }),
  );
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  expect(await screen.findByText(appointment.client_name)).toBeVisible();
  expect(
    screen.queryByRole("button", { name: /Não compareceu/ }),
  ).not.toBeInTheDocument();
});

test("reavalia o início pelo tempo decorrido ao retomar a janela com o relógio atrasado", async () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date(`${date}T10:00:00Z`));
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(json(agenda));
  const elapsed = vi.spyOn(performance, "now").mockReturnValue(0);
  await act(async () => {
    render(<AgendaWorkspace owner={false} professionalId="professional" />);
  });
  const action = { name: /Não compareceu.*Cliente fictício/ };
  expect(screen.queryByRole("button", action)).not.toBeInTheDocument();
  elapsed.mockReturnValue(1000);
  fireEvent.focus(window);
  expect(screen.getByRole("button", action)).toBeEnabled();
});

test("confirma correções pelo proprietário e recarrega a Agenda quando a versão muda", async () => {
  let current = { ...appointment, state: "canceled" };
  const attempts: unknown[] = [];
  vi.spyOn(Date, "now").mockReturnValue(Date.parse(`${date}T11:30:00Z`));
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (url, init) => {
      if (String(url).startsWith("/api/v1/appointments/alerts")) {
        return json({
          time_zone: timeZone,
          as_of: `${date}T00:00:00Z`,
          items: [],
          limit: 20,
          offset: 0,
          has_more: false,
        });
      }
      if (String(url).startsWith("/api/v1/professionals")) {
        return json({
          items: [],
          limit: 20,
          offset: 0,
          has_more: false,
          can_write: true,
        });
      }
      if (init?.method === "POST") {
        attempts.push(JSON.parse(String(init.body)));
        if (attempts.length === 1) {
          current = { ...current, version: "2" };
          return json(
            {
              code: "appointment_changed",
              message: "Conflito",
              request_id: "test",
            },
            409,
          );
        }
        current = { ...current, state: "scheduled", version: "3" };
        return json({
          appointment: current,
          time_zone: timeZone,
          terms: { price_cents: 1200, duration_minutes: 30 },
        });
      }
      return json({ ...agenda, appointments: [current] });
    });
  render(<AgendaWorkspace owner />);
  const action = { name: /Corrigir estado de Cliente fictício/ };
  async function openCorrection() {
    fireEvent.click(await screen.findByRole("button", action));
    const modal = within(
      screen.getByRole("dialog", { name: "Corrigir estado do agendamento" }),
    );
    const submit = modal.getByRole("button", { name: "Confirmar" });
    fireEvent.change(modal.getByLabelText("Novo estado"), {
      target: { value: "scheduled" },
    });
    expect(submit).toBeDisabled();
    fireEvent.change(modal.getByLabelText("Justificativa"), {
      target: { value: "Estado conferido" },
    });
    fireEvent.click(submit);
    return modal;
  }
  const stale = await openCorrection();
  expect(await stale.findByText("O agendamento mudou.")).toBeVisible();
  fireEvent.click(stale.getByRole("button", { name: "Atualizar agenda" }));
  const saved = await openCorrection();
  expect(await saved.findByText("Estado corrigido")).toBeVisible();
  expect(attempts).toEqual([
    { version: "1", target_state: "scheduled", reason: "Estado conferido" },
    { version: "2", target_state: "scheduled", reason: "Estado conferido" },
  ]);
  expect(
    fetcher.mock.calls.filter(
      ([url, init]) =>
        String(url).endsWith("/appointment/state-correction") &&
        init?.method === "POST",
    ),
  ).toHaveLength(2);
  fireEvent.click(saved.getByRole("button", { name: "Fechar" }));
  expect(screen.getByText("Agendado")).toBeVisible();
  expect(screen.queryByRole("button", action)).not.toBeInTheDocument();
});

test("consulta o histórico em modo somente leitura e recupera uma falha de leitura", async () => {
  let requests = 0;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => {
    if (!String(url).includes("/history?"))
      return json({ ...agenda, can_write: false });
    if (++requests === 1)
      return json(
        { code: "internal_error", message: "Erro.", request_id: "test" },
        503,
      );
    return json({
      appointment_id: appointment.id,
      time_zone: timeZone,
      limit: 20,
      offset: 0,
      has_more: false,
      items: [
        {
          id: "block-event",
          kind: "state_change",
          changed_at: `${date}T13:00:00Z`,
          actor: { source: "block", role: "owner" },
          previous_state: "scheduled",
          new_state: "canceled",
          reason: "Ajuste de bloqueio",
        },
        {
          id: "1",
          kind: "rescheduling",
          changed_at: `${date}T11:30:00Z`,
          actor: { source: "client" },
          before: {
            starts_at: `${date}T12:00:00Z`,
            ends_at: `${date}T12:30:00Z`,
            professional_name: "Lu",
            service_name: "Corte",
            price_cents: 1200,
            duration_minutes: 30,
          },
          after: {
            starts_at: `${date}T13:00:00Z`,
            ends_at: `${date}T13:45:00Z`,
            professional_name: "Lu",
            service_name: "Corte e barba",
            price_cents: 2000,
            duration_minutes: 45,
          },
        },
      ],
    });
  });
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Histórico de Cliente fictício/,
    }),
  );
  const modal = within(
    screen.getByRole("dialog", { name: "Histórico do agendamento" }),
  );
  expect(
    await modal.findByText("Não foi possível carregar o histórico"),
  ).toBeVisible();
  fireEvent.click(modal.getByRole("button", { name: "Tentar novamente" }));
  expect(await modal.findByText("Ajuste de bloqueio")).toBeVisible();
  expect(modal.getByText(/Bloqueio · Proprietário/)).toBeVisible();
  expect(modal.getByText("Cliente")).toBeVisible();
  expect(modal.getByText(/Corte e barba.*45 min/)).toBeVisible();
  expect(modal.getAllByText(/10:00 GMT-03:00/).length).toBeGreaterThan(0);
});

test("mostra correções e anulações do registro financeiro no histórico", async () => {
  const actor = { source: "staff", role: "owner" };
  vi.spyOn(globalThis, "fetch").mockImplementation(async (url) =>
    String(url).includes("/history?")
      ? json({
          appointment_id: appointment.id,
          time_zone: timeZone,
          limit: 20,
          offset: 0,
          has_more: false,
          items: [
            {
              id: "void",
              kind: "receipt_void",
              changed_at: `${date}T14:00:00Z`,
              actor,
              reason: "Lançado por engano",
              receipt: { charged_amount_cents: 0, commission_amount_cents: 0 },
            },
            {
              id: "correction",
              kind: "receipt_correction",
              changed_at: `${date}T13:00:00Z`,
              actor,
              reason: "Cortesia",
              before: {
                charged_amount_cents: 1200,
                payment_method: "card",
                commission_amount_cents: 120,
              },
              after: { charged_amount_cents: 0, commission_amount_cents: 0 },
            },
          ],
        })
      : json(agenda),
  );
  render(<AgendaWorkspace owner={false} professionalId="professional" />);
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Histórico de Cliente fictício/,
    }),
  );
  const modal = within(
    screen.getByRole("dialog", { name: "Histórico do agendamento" }),
  );
  expect(await modal.findByText("Registro financeiro anulado")).toBeVisible();
  expect(modal.getByText("Lançado por engano")).toBeVisible();
  expect(modal.getByText(/^R\$\s0,00 · Comissão R\$\s0,00$/)).toBeVisible();
  expect(modal.getByText("Correção do atendimento")).toBeVisible();
  expect(
    modal.getByText(/^Antes · R\$\s12,00 · Cartão · Comissão R\$\s1,20$/),
  ).toBeVisible();
  expect(
    modal.getByText(/^Depois · R\$\s0,00 · Comissão R\$\s0,00$/),
  ).toBeVisible();
  expect(modal.getByText("Cortesia")).toBeVisible();
});

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
