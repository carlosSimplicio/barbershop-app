import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { AgendaEntry, AgendaWorkspace } from "./agenda-workspace";

const session = vi.hoisted(() => vi.fn());
const router = vi.hoisted(() => ({ replace: vi.fn() }));
const reload = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: () => ({ reload, ...session() }),
}));

afterEach(() => {
  session.mockReset();
  router.replace.mockReset();
  reload.mockClear();
  vi.restoreAllMocks();
});

test("abre na data civil da API e filtra por um profissional inativo", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input) => {
      const url = route(input);
      if (url.pathname.endsWith("/alerts")) {
        return json({
          time_zone: "Atlantic/Azores",
          as_of: "2027-10-31T00:00:00Z",
          items: [],
          limit: 20,
          offset: 0,
          has_more: false,
        });
      }
      if (url.pathname.endsWith("/professionals")) {
        return json({
          items: [
            {
              id: "inactive",
              name: "Lu",
              email: "lu@example.test",
              active: false,
            },
          ],
          limit: 20,
          offset: 0,
          has_more: false,
          can_write: false,
        });
      }
      const selected = url.searchParams.get("professional_id");
      return json(
        agenda(
          selected ? "Cliente da Lu" : "Cliente inicial",
          selected ?? "active",
        ),
      );
    });
  render(<AgendaWorkspace owner />);

  expect(await screen.findByText("Cliente inicial")).toBeInTheDocument();
  expect(screen.getByLabelText("Data")).toHaveValue("2027-10-31");
  expect(screen.getByText("Modo somente leitura")).toBeInTheDocument();
  expect(screen.getByText("Não compareceu")).toBeInTheDocument();
  // Intl can render a zero offset with or without an explicit +00:00.
  expect(screen.getByText(/^00:15 GMT(?:\+00:00)?$/)).toBeInTheDocument();
  expect(screen.getByText("00:30 GMT-01:00")).toBeInTheDocument();
  expect(
    screen.getByRole("option", { name: "Lu (Inativo)" }),
  ).toBeInTheDocument();

  fireEvent.change(screen.getByRole("combobox", { name: "Profissional" }), {
    target: { value: "inactive" },
  });
  expect(await screen.findByText("Cliente da Lu")).toBeInTheDocument();
  expect(screen.queryByText("Cliente inicial")).not.toBeInTheDocument();
  expect(
    fetcher.mock.calls.some(
      ([input]) =>
        route(input).searchParams.get("professional_id") === "inactive",
    ),
  ).toBe(true);
});

test("descarta a resposta antiga quando a profissional troca de dia", async () => {
  let finishFirst: ((response: Response) => void) | undefined;
  let originalSignal: AbortSignal | null | undefined;
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation((input, init) => {
      const date = route(input).searchParams.get("date");
      if (date)
        return Promise.resolve(json({ ...agenda(), date, appointments: [] }));
      originalSignal = init?.signal;
      return new Promise((resolve) => {
        finishFirst = resolve;
      });
    });
  render(<AgendaWorkspace owner={false} professionalId="active" />);
  expect(screen.queryByLabelText("Profissional")).not.toBeInTheDocument();
  expect(screen.getByText("Carregando agenda…")).toBeInTheDocument();
  expect(finishFirst).toBeDefined();

  fireEvent.change(screen.getByLabelText("Data"), {
    target: { value: "2027-11-01" },
  });
  expect(
    await screen.findByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeInTheDocument();
  expect(originalSignal?.aborted).toBe(true);
  await act(async () => finishFirst?.(json(agenda("Cliente de outro dia"))));
  expect(screen.queryByText("Cliente de outro dia")).not.toBeInTheDocument();
  expect(
    fetcher.mock.calls.every(([input]) =>
      route(input).pathname.endsWith("/appointments"),
    ),
  ).toBe(true);
});

test("remove o conteúdo da sessão anterior e oferece nova tentativa após erro", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(json(agenda("Cliente anterior")))
    .mockResolvedValueOnce(json({ code: "internal_error" }, 503))
    .mockResolvedValueOnce(json(agenda("Outro cliente", "peer")));
  session.mockReturnValue(authenticatedProfessional("active"));
  const view = render(<AgendaEntry />);
  expect(await screen.findByText("Cliente anterior")).toBeInTheDocument();

  session.mockReturnValue(authenticatedProfessional("peer"));
  view.rerender(<AgendaEntry />);
  expect(screen.queryByText("Cliente anterior")).not.toBeInTheDocument();
  expect(
    await screen.findByText("Não foi possível consultar a agenda"),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  expect(await screen.findByText("Outro cliente")).toBeInTheDocument();
  await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(3));
});

test("exibe reservas e o estado vazio quando o backend anterior não envia a referência de horário", async () => {
  const page = agenda("Cliente da agenda");
  const appointment = { ...page.appointments[0], state: "scheduled" };
  const priorResponse = { ...page, as_of: undefined, can_write: true };
  const emptyDate = "2027-11-01";
  vi.spyOn(Date, "now").mockReturnValue(Date.parse(appointment.ends_at));
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(
      json({ ...priorResponse, appointments: [appointment] }),
    )
    .mockResolvedValueOnce(
      json({ ...priorResponse, date: emptyDate, appointments: [] }),
    );
  render(<AgendaWorkspace owner={false} professionalId="active" />);

  expect(await screen.findByText(appointment.client_name)).toBeVisible();
  expect(screen.getByRole("button", { name: /Reagendar/ })).toBeEnabled();
  expect(
    screen.queryByRole("button", { name: /Não compareceu/ }),
  ).not.toBeInTheDocument();

  fireEvent.change(screen.getByLabelText("Data"), {
    target: { value: emptyDate },
  });
  expect(
    await screen.findByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeVisible();
  expect(
    screen.queryByText("Não foi possível consultar a agenda"),
  ).not.toBeInTheDocument();
});

test("mantém a data exibida ao paginar mesmo depois da meia-noite", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input) => {
      const params = route(input).searchParams;
      const offset = Number(params.get("offset"));
      const date = params.get("date") ?? (offset ? "2027-11-01" : "2027-10-31");
      return json({
        ...agenda(`Cliente de ${date}`, "active"),
        date,
        offset,
        has_more: offset === 0,
      });
    });
  render(<AgendaWorkspace owner={false} professionalId="active" />);
  expect(await screen.findByText("Cliente de 2027-10-31")).toBeInTheDocument();

  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  expect(await screen.findByText("Página 2")).toBeInTheDocument();
  expect(route(fetcher.mock.calls[1][0]).searchParams.get("date")).toBe(
    "2027-10-31",
  );
  expect(screen.getByText("Cliente de 2027-10-31")).toBeInTheDocument();
});

test("retira a lista e encaminha para a troca de senha quando a API exige", async () => {
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(json(agenda("Cliente privado")))
    .mockResolvedValueOnce(
      json(
        {
          code: "password_change_required",
          request_id: "test",
          message: "Defina uma nova senha.",
        },
        403,
      ),
    );
  render(<AgendaWorkspace owner={false} professionalId="active" />);
  expect(await screen.findByText("Cliente privado")).toBeInTheDocument();

  fireEvent.click(screen.getByRole("button", { name: "Atualizar lista" }));
  await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/testes"));
  expect(reload).toHaveBeenCalledOnce();
  expect(screen.queryByText("Cliente privado")).not.toBeInTheDocument();
});

test("repete o cadastro com a mesma chave e pede confirmação dos novos termos", async () => {
  const professionalId = "1eb8ab91-eda6-49e1-9d9e-93f3cefbd354";
  const serviceId = "4ea7c447-a264-4e75-9f6c-ad897253d719";
  const created = {
    ...agenda("Cliente interno", professionalId).appointments[0],
    id: "ba77e58b-ede5-44e7-8a1c-4ebda3df9ebb",
    service_id: serviceId,
    state: "scheduled",
    ends_at: "2027-10-31T00:45:00Z",
  };
  const submitted: Array<{
    operation_key: string;
    expected_price_cents: number;
  }> = [];
  const terms = { price_cents: 1500, duration_minutes: 30 };
  let firstSubmission: ((response: Response) => void) | undefined;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = route(input);
    if (url.pathname.endsWith("/options"))
      return json({
        time_zone: "Atlantic/Azores",
        services: [
          {
            id: serviceId,
            name: "Corte",
            ...terms,
            professionals: [{ id: professionalId, name: "Lu" }],
          },
        ],
      });
    if (url.pathname.endsWith("/availability"))
      return json({
        date: "2027-10-31",
        time_zone: "Atlantic/Azores",
        terms,
        slots: [created],
      });
    if (init?.method === "POST") {
      submitted.push(JSON.parse(String(init.body)));
      if (submitted.length === 1)
        return new Promise((resolve) => {
          firstSubmission = resolve;
        });
      if (submitted.length === 2)
        return json(
          {
            code: "terms_changed",
            request_id: "test",
            message: "Confira.",
            current_terms: { ...terms, price_cents: 1800 },
            slot_available: true,
          },
          409,
        );
      return json(
        {
          appointment: created,
          terms: { ...terms, price_cents: 1800 },
          time_zone: "Atlantic/Azores",
        },
        201,
      );
    }
    return json({ ...agenda(), appointments: [], can_write: true });
  });
  render(<AgendaWorkspace owner={false} professionalId={professionalId} />);
  expect(
    await screen.findByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Novo agendamento" }));
  expect(
    await screen.findByRole("option", { name: "Corte" }),
  ).toBeInTheDocument();
  fireEvent.change(screen.getByRole("combobox", { name: "Serviço" }), {
    target: { value: serviceId },
  });
  fireEvent.click(await screen.findByRole("button", { name: /00:15/ }));
  fireEvent.change(screen.getByLabelText("Nome do cliente"), {
    target: { value: "Cliente interno" },
  });
  fireEvent.change(screen.getByLabelText("Telefone"), {
    target: { value: "11987654321" },
  });
  const save = screen.getByRole("button", { name: "Agendar" });
  fireEvent.click(save);
  expect(save).toBeDisabled();
  fireEvent.click(save);
  expect(submitted).toHaveLength(1);
  await act(async () =>
    firstSubmission?.(
      json(
        { code: "internal_error", request_id: "test", message: "Erro." },
        503,
      ),
    ),
  );
  expect(
    await screen.findByText("Não foi possível confirmar o agendamento."),
  ).toBeInTheDocument();
  expect(screen.getByLabelText("Nome do cliente")).toHaveValue(
    "Cliente interno",
  );
  fireEvent.click(save);
  expect(
    await screen.findByText("Confira o preço e a duração atualizados."),
  ).toBeInTheDocument();
  expect(screen.getByText(/18,00/)).toBeInTheDocument();
  expect(submitted).toHaveLength(2);
  expect(submitted[0].operation_key).toBe(submitted[1].operation_key);
  fireEvent.click(save);
  expect(await screen.findByText("Agendamento confirmado")).toBeInTheDocument();
  expect(screen.getByText("Cliente interno")).toBeInTheDocument();
  expect(submitted[2].expected_price_cents).toBe(1800);
  expect(submitted[2].operation_key).not.toBe(submitted[1].operation_key);
});

test("ignora os horários de uma data anterior no formulário de cadastro", async () => {
  const professionalId = "f6337390-13be-4cb7-a088-bbb071102954";
  const serviceId = "1f5bc481-756f-425e-b5af-dfc103de1ba4";
  const zone = "Atlantic/Azores";
  const terms = { price_cents: 1500, duration_minutes: 30 };
  let previous: ((result: Response) => void) | undefined;
  let previousSignal: AbortSignal | null | undefined;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = route(input);
    if (url.pathname.endsWith("/options"))
      return json({
        time_zone: zone,
        services: [
          {
            id: serviceId,
            name: "Corte",
            ...terms,
            professionals: [{ id: professionalId, name: "Lu" }],
          },
        ],
      });
    if (url.pathname.endsWith("/availability")) {
      const date = url.searchParams.get("date");
      if (date === "2027-10-31") {
        previousSignal = init?.signal;
        return new Promise((resolve) => {
          previous = resolve;
        });
      }
      return json({ date, time_zone: zone, terms, slots: [] });
    }
    return json({ ...agenda(), appointments: [], can_write: true });
  });
  render(<AgendaWorkspace owner={false} professionalId={professionalId} />);
  expect(
    await screen.findByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Novo agendamento" }));
  expect(
    await screen.findByRole("option", { name: "Corte" }),
  ).toBeInTheDocument();
  fireEvent.change(screen.getByRole("combobox", { name: "Serviço" }), {
    target: { value: serviceId },
  });
  await waitFor(() => expect(previous).toBeDefined());
  fireEvent.change(screen.getByLabelText("Data do agendamento"), {
    target: { value: "2027-11-01" },
  });
  expect(
    await screen.findByText("Nenhum horário disponível neste dia."),
  ).toBeInTheDocument();
  expect(previousSignal?.aborted).toBe(true);
  await act(async () =>
    previous?.(
      json({
        date: "2027-10-31",
        time_zone: zone,
        terms,
        slots: [
          {
            starts_at: "2027-10-31T00:15:00Z",
            ends_at: "2027-10-31T00:45:00Z",
          },
        ],
      }),
    ),
  );
  expect(
    screen.queryByRole("button", { name: /00:15/ }),
  ).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Agendar" })).toBeDisabled();
});

test("recarrega as opções se o fuso mudar e conserva o cliente no formulário", async () => {
  const professionalId = "f6337390-13be-4cb7-a088-bbb071102954";
  const serviceId = "1f5bc481-756f-425e-b5af-dfc103de1ba4";
  const originalZone = "America/Sao_Paulo";
  const currentZone = "Atlantic/Azores";
  const terms = { price_cents: 1500, duration_minutes: 30 };
  let optionsRequests = 0;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = route(input);
    if (url.pathname.endsWith("/options")) {
      optionsRequests += 1;
      return json({
        time_zone: optionsRequests === 1 ? originalZone : currentZone,
        services: [
          {
            id: serviceId,
            name: "Corte",
            ...terms,
            professionals: [{ id: professionalId, name: "Lu" }],
          },
        ],
      });
    }
    if (url.pathname.endsWith("/availability"))
      return json({
        date: "2027-10-31",
        time_zone: currentZone,
        terms,
        slots: [
          {
            starts_at: "2027-10-31T00:15:00Z",
            ends_at: "2027-10-31T00:45:00Z",
          },
        ],
      });
    return json({
      ...agenda(),
      time_zone: originalZone,
      appointments: [],
      can_write: true,
    });
  });
  render(<AgendaWorkspace owner={false} professionalId={professionalId} />);
  expect(
    await screen.findByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Novo agendamento" }));
  expect(
    await screen.findByRole("option", { name: "Corte" }),
  ).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText("Nome do cliente"), {
    target: { value: "Rascunho" },
  });
  fireEvent.change(screen.getByRole("combobox", { name: "Serviço" }), {
    target: { value: serviceId },
  });
  await waitFor(() => expect(optionsRequests).toBe(2));
  expect(
    await screen.findByRole("option", { name: "Corte" }),
  ).toBeInTheDocument();
  expect(screen.getByLabelText("Nome do cliente")).toHaveValue("Rascunho");
  fireEvent.change(screen.getByRole("combobox", { name: "Serviço" }), {
    target: { value: serviceId },
  });
  expect(
    await screen.findByRole("button", { name: /00:15/ }),
  ).toBeInTheDocument();
  expect(
    screen.getByText("Horários no fuso Atlantic/Azores"),
  ).toBeInTheDocument();
});

test("mostra o horário vigente se a reserva foi reagendada antes da repetição", async () => {
  const professionalId = "f6337390-13be-4cb7-a088-bbb071102954";
  const serviceId = "1f5bc481-756f-425e-b5af-dfc103de1ba4";
  const zone = "Atlantic/Azores";
  const terms = { price_cents: 1500, duration_minutes: 30 };
  const attempts: string[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = route(input);
    if (url.pathname.endsWith("/options"))
      return json({
        time_zone: zone,
        services: [
          {
            id: serviceId,
            name: "Corte",
            ...terms,
            professionals: [{ id: professionalId, name: "Lu" }],
          },
        ],
      });
    if (url.pathname.endsWith("/availability"))
      return json({
        date: "2027-10-31",
        time_zone: zone,
        terms,
        slots: [
          {
            starts_at: "2027-10-31T00:15:00Z",
            ends_at: "2027-10-31T00:45:00Z",
          },
        ],
      });
    if (init?.method === "POST") {
      attempts.push(JSON.parse(String(init.body)).operation_key);
      if (attempts.length === 1)
        return json(
          { code: "internal_error", request_id: "test", message: "Erro." },
          503,
        );
      return json(
        {
          time_zone: zone,
          terms,
          appointment: {
            ...agenda("Cliente interno", professionalId).appointments[0],
            id: "ba77e58b-ede5-44e7-8a1c-4ebda3df9ebb",
            service_id: serviceId,
            version: "1",
            state: "scheduled",
            starts_at: "2027-11-01T14:00:00Z",
            ends_at: "2027-11-01T14:30:00Z",
          },
        },
        201,
      );
    }
    return json({ ...agenda(), appointments: [], can_write: true });
  });
  render(<AgendaWorkspace owner={false} professionalId={professionalId} />);
  expect(
    await screen.findByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Novo agendamento" }));
  expect(
    await screen.findByRole("option", { name: "Corte" }),
  ).toBeInTheDocument();
  fireEvent.change(screen.getByRole("combobox", { name: "Serviço" }), {
    target: { value: serviceId },
  });
  fireEvent.click(await screen.findByRole("button", { name: /00:15/ }));
  fireEvent.change(screen.getByLabelText("Nome do cliente"), {
    target: { value: "Cliente interno" },
  });
  fireEvent.change(screen.getByLabelText("Telefone"), {
    target: { value: "11987654321" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Agendar" }));
  expect(
    await screen.findByText("Não foi possível confirmar o agendamento."),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Agendar" }));
  expect(
    await screen.findByText(/01\/11\/2027.*13:00 GMT-01:00/),
  ).toBeInTheDocument();
  expect(
    screen.getByText("O horário foi alterado após a primeira confirmação."),
  ).toBeInTheDocument();
  expect(attempts).toHaveLength(2);
  expect(attempts[0]).toBe(attempts[1]);
  fireEvent.click(screen.getByRole("button", { name: "Fechar" }));
  expect(screen.getByLabelText("Data")).toHaveValue("2027-10-31");
  expect(
    screen.getByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeInTheDocument();
});

test("preserva a data consultada enquanto a digitação está incompleta", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input) => {
      const date = route(input).searchParams.get("date") ?? "2027-10-31";
      return json({ ...agenda(`Cliente de ${date}`), date });
    });
  render(<AgendaWorkspace owner={false} professionalId="active" />);
  expect(await screen.findByText("Cliente de 2027-10-31")).toBeInTheDocument();
  const field = screen.getByLabelText("Data");
  fireEvent.change(field, { target: { value: "2027-11-10" } });
  expect(await screen.findByText("Cliente de 2027-11-10")).toBeInTheDocument();
  expect(fetcher).toHaveBeenCalledTimes(2);

  for (const value of ["", "0002-11-10", "0020-11-10", "0202-11-10"]) {
    fireEvent.change(field, { target: { value } });
    expect(field).toHaveValue(value);
    expect(screen.getByText("Cliente de 2027-11-10")).toBeInTheDocument();
  }
  expect(fetcher).toHaveBeenCalledTimes(2);
  fireEvent.blur(field);
  expect(field).toHaveValue("2027-11-10");

  fireEvent.change(field, { target: { value: "" } });
  fireEvent.change(field, { target: { value: "2028-11-10" } });
  expect(await screen.findByText("Cliente de 2028-11-10")).toBeInTheDocument();
  expect(fetcher).toHaveBeenCalledTimes(3);

  fireEvent.change(field, { target: { value: "" } });
  fireEvent.click(screen.getByRole("button", { name: "Hoje" }));
  expect(await screen.findByText("Cliente de 2027-10-31")).toBeInTheDocument();
  expect(field).toHaveValue("2027-10-31");
});

test("libera as ações quando uma nova consulta confirma o acesso restaurado", async () => {
  let canWrite = true;
  const scheduled = {
    ...agenda("Cliente marcado").appointments[0],
    state: "scheduled",
  };
  vi.spyOn(globalThis, "fetch").mockImplementation(async (_input, init) =>
    init?.method === "POST"
      ? json(
          { code: "read_only", request_id: "test", message: "Expirado." },
          403,
        )
      : json({ ...agenda(), appointments: [scheduled], can_write: canWrite }),
  );
  render(<AgendaWorkspace owner={false} professionalId="active" />);
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Cancelar agendamento de Cliente marcado/,
    }),
  );
  fireEvent.change(screen.getByLabelText("Justificativa"), {
    target: { value: "Pedido recebido" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Confirmar" }));
  expect(
    await screen.findByText(/Você pode consultar a agenda/),
  ).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Voltar" }));
  const create = screen.getByRole("button", { name: "Novo agendamento" });
  expect(create).toBeDisabled();

  canWrite = false;
  fireEvent.click(screen.getByRole("button", { name: "Atualizar lista" }));
  expect(await screen.findByText("Cliente marcado")).toBeInTheDocument();
  expect(create).toBeDisabled();

  canWrite = true;
  fireEvent.click(screen.getByRole("button", { name: "Atualizar lista" }));
  await waitFor(() => expect(create).toBeEnabled());
  expect(
    screen.queryByText(/Você pode consultar a agenda/),
  ).not.toBeInTheDocument();
  expect(
    screen.getByRole("button", {
      name: /Cancelar agendamento de Cliente marcado/,
    }),
  ).toBeEnabled();
});

function route(input: RequestInfo | URL) {
  return new URL(String(input), "https://example.test");
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function agenda(client = "Cliente", professional = "active") {
  return {
    date: "2027-10-31",
    time_zone: "Atlantic/Azores",
    as_of: "2027-10-31T00:00:00Z",
    limit: 20,
    offset: 0,
    has_more: false,
    can_write: false,
    appointments: [
      {
        id: "appointment",
        professional_id: professional,
        professional_name: "Lu",
        service_id: "service",
        service_name: "Corte",
        client_name: client,
        starts_at: "2027-10-31T00:15:00Z",
        ends_at: "2027-10-31T01:30:00Z",
        state: "no_show",
        version: "0",
      },
    ],
  };
}

function authenticatedProfessional(id: string) {
  return {
    state: {
      status: "authenticated",
      principal: {
        role: "professional",
        user_id: id,
        establishment_id: "tenant",
      },
    },
  };
}
