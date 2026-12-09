import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { PublicAppointmentLookup } from "./public-appointment-lookup";

const slug = "barbearia";
const phone = "1100000001";
const formattedPhone = "(11) 0000-0001";
const timeZone = "America/New_York";

function appointment(id: number, service: string, startsAt: string) {
  return {
    id: `00000000-0000-4000-8000-${String(id).padStart(12, "0")}`,
    service_name: service,
    professional_name: "Ana",
    starts_at: startsAt,
    version: "0",
  };
}

function page(appointments: ReturnType<typeof appointment>[], cursor?: string) {
  return Response.json({
    time_zone: timeZone,
    appointments,
    next_cursor: cursor,
  });
}

function changePhone(value = phone) {
  fireEvent.change(screen.getByLabelText("Telefone com DDD"), {
    target: { value },
  });
}

function submit() {
  fireEvent.submit(screen.getByRole("form", { name: "Meus agendamentos" }));
}

function deferredResponse() {
  let resolve!: (value: Response) => void;
  const promise = new Promise<Response>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

afterEach(() => vi.unstubAllGlobals());

const rescheduleService = "00000000-0000-4000-8000-000000000010";
const rescheduleProfessional = "00000000-0000-4000-8000-000000000011";
const targetService = "00000000-0000-4000-8000-000000000012";
const targetProfessional = "00000000-0000-4000-8000-000000000013";
const targetStart = "2027-11-08T14:30:00Z";
const targetEnd = "2027-11-08T15:15:00Z";
const targetTerms = { price_cents: 3500, duration_minutes: 45 };

function reschedulingFixture() {
  const item = appointment(1, "Corte", "2027-11-07T05:30:00Z");
  const reservation = {
    ...item,
    version: "0",
    ends_at: "2027-11-07T06:00:00Z",
    service_id: rescheduleService,
    professional_id: rescheduleProfessional,
    price_cents: 2000,
    duration_minutes: 30,
  };
  const options = {
    reservation,
    catalog: {
      time_zone: timeZone,
      services: [
        {
          id: rescheduleService,
          name: "Corte",
          price_cents: 2000,
          duration_minutes: 30,
          professionals: [{ id: rescheduleProfessional, name: "Ana" }],
        },
        {
          id: targetService,
          name: "Barba",
          ...targetTerms,
          professionals: [{ id: targetProfessional, name: "Luís" }],
        },
      ],
    },
  };
  const confirmation = {
    time_zone: timeZone,
    reservation: {
      ...reservation,
      version: "1",
      service_id: targetService,
      service_name: "Barba",
      professional_id: targetProfessional,
      professional_name: "Luís",
      starts_at: targetStart,
      ends_at: targetEnd,
      ...targetTerms,
    },
  };
  const initialAvailability = {
    time_zone: timeZone,
    date: "2027-11-07",
    slots: [],
    terms: { price_cents: 2000, duration_minutes: 30 },
  };
  const targetAvailability = {
    time_zone: timeZone,
    date: "2027-11-08",
    slots: [{ starts_at: targetStart, ends_at: targetEnd }],
    terms: targetTerms,
  };
  return {
    item,
    options,
    confirmation,
    initialAvailability,
    targetAvailability,
  };
}

test("reagenda para outro serviço, profissional e dia, repete a tentativa e invalida a paginação após sucesso", async () => {
  const {
    item,
    options,
    confirmation,
    initialAvailability,
    targetAvailability,
  } = reschedulingFixture();
  const pending = deferredResponse();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([item], "next-page"))
    .mockResolvedValueOnce(Response.json(options))
    .mockResolvedValueOnce(Response.json(initialAvailability))
    .mockResolvedValueOnce(Response.json(targetAvailability))
    .mockReturnValueOnce(pending.promise)
    .mockResolvedValueOnce(Response.json(confirmation))
    .mockResolvedValueOnce(page([confirmation.reservation]));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  fireEvent.click(
    await screen.findByRole("button", { name: /Reagendar Corte com Ana/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Reagendar agendamento" }),
  );
  await dialog.findByText("Nenhum horário disponível nesta data.");
  fireEvent.change(dialog.getByLabelText("Serviço"), {
    target: { value: targetService },
  });
  fireEvent.change(dialog.getByLabelText("Data"), {
    target: { value: "2027-11-08" },
  });
  fireEvent.change(dialog.getByLabelText("Profissional"), {
    target: { value: targetProfessional },
  });
  fireEvent.click(await dialog.findByRole("button", { name: /09:30/ }));
  expect(dialog.getByText(/R\$\s*35,00 · 45 min/)).toBeVisible();
  const confirm = dialog.getByRole("button", { name: "Confirmar" });
  fireEvent.click(confirm);
  expect(dialog.getByRole("button", { name: "Voltar" })).toBeDisabled();
  await act(async () =>
    pending.resolve(
      Response.json(
        { code: "internal_error", message: "bruta", request_id: "req" },
        { status: 500 },
      ),
    ),
  );
  expect(await dialog.findByText("Não foi possível reagendar")).toBeVisible();
  expect(dialog.queryByText("bruta")).not.toBeInTheDocument();
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(await screen.findByText("Agendamento reagendado.")).toBeVisible();
  expect(screen.getByText(/Barba com Luís/)).toBeVisible();
  await waitFor(() =>
    expect(screen.getByLabelText("Telefone com DDD")).toHaveFocus(),
  );
  expect(
    screen.queryByRole("button", { name: "Próxima" }),
  ).not.toBeInTheDocument();
  const [path, request] = fetch.mock.calls[4];
  expect(path).toBe(
    "/api/v1/public/establishments/barbearia/appointments/reschedule",
  );
  expect(request).toMatchObject({ method: "POST", credentials: "omit" });
  expect(JSON.parse(request.body)).toEqual({
    appointment_id: item.id,
    phone: formattedPhone,
    version: "0",
    service_id: targetService,
    professional_id: targetProfessional,
    starts_at: targetStart,
    time_zone: timeZone,
    expected_price_cents: 3500,
    expected_duration_minutes: 45,
    operation_key: expect.any(String),
  });
  expect(fetch.mock.calls[5][1].body).toBe(request.body);
  expect(fetch).toHaveBeenCalledTimes(6);
  submit();
  expect(
    await screen.findByRole("button", { name: /Reagendar Barba com Luís/ }),
  ).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[6][1].body)).toEqual({
    phone: formattedPhone,
  });
});

test("ignora horários de outra data e cancela a consulta ao sair da página", async () => {
  const { item, options, initialAvailability, targetAvailability } =
    reschedulingFixture();
  const oldRead = deferredResponse();
  const pending = deferredResponse();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([item]))
    .mockResolvedValueOnce(Response.json(options))
    .mockReturnValueOnce(oldRead.promise)
    .mockResolvedValueOnce(Response.json(targetAvailability))
    .mockReturnValueOnce(pending.promise);
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  fireEvent.click(
    await screen.findByRole("button", { name: /Reagendar Corte com Ana/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Reagendar agendamento" }),
  );
  await dialog.findByText("Consultando horários…");
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  fireEvent.change(dialog.getByLabelText("Data"), {
    target: { value: "2027-11-08" },
  });
  const slot = await dialog.findByRole("button", { name: /09:30/ });
  expect(fetch.mock.calls[2][1].signal.aborted).toBe(true);
  await act(async () => oldRead.resolve(Response.json(initialAvailability)));
  expect(slot).toBeVisible();
  fireEvent.change(dialog.getByLabelText("Data"), {
    target: { value: "2027-11-09" },
  });
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(5));
  fireEvent(window, new Event("pagehide"));
  expect(fetch.mock.calls[4][1].signal.aborted).toBe(true);
  await act(async () => pending.resolve(Response.json(targetAvailability)));
  expect(
    screen.queryByRole("dialog", { name: "Reagendar agendamento" }),
  ).not.toBeInTheDocument();
  expect(screen.getByLabelText("Telefone com DDD")).toHaveValue("");
});

test("exige nova confirmação quando os termos do serviço de destino mudam", async () => {
  const {
    item,
    options,
    initialAvailability,
    targetAvailability,
    confirmation,
  } = reschedulingFixture();
  const newTerms = { price_cents: 4200, duration_minutes: 50 };
  const newEnd = "2027-11-08T15:20:00Z";
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([item]))
    .mockResolvedValueOnce(Response.json(options))
    .mockResolvedValueOnce(Response.json(initialAvailability))
    .mockResolvedValueOnce(Response.json(targetAvailability))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "terms_changed",
          message: "bruta",
          request_id: "req",
          current_terms: { price_cents: 4000, duration_minutes: 48 },
          slot_available: true,
        },
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(
      Response.json({
        ...targetAvailability,
        terms: newTerms,
        slots: [{ starts_at: targetStart, ends_at: newEnd }],
      }),
    )
    .mockResolvedValueOnce(
      Response.json({
        ...confirmation,
        reservation: {
          ...confirmation.reservation,
          ...newTerms,
          ends_at: newEnd,
        },
      }),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  fireEvent.click(
    await screen.findByRole("button", { name: /Reagendar Corte com Ana/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Reagendar agendamento" }),
  );
  await dialog.findByText("Nenhum horário disponível nesta data.");
  fireEvent.change(dialog.getByLabelText("Serviço"), {
    target: { value: targetService },
  });
  fireEvent.change(dialog.getByLabelText("Data"), {
    target: { value: "2027-11-08" },
  });
  fireEvent.change(dialog.getByLabelText("Profissional"), {
    target: { value: targetProfessional },
  });
  fireEvent.click(await dialog.findByRole("button", { name: /09:30/ }));
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(await dialog.findByText("O preço ou a duração mudou")).toBeVisible();
  expect(await dialog.findByText(/^R\$\s*42,00 · 50 min$/)).toBeVisible();
  expect(dialog.queryByText(/R\$\s*40,00/)).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(6);
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(await screen.findByText("Agendamento reagendado.")).toBeVisible();
  const firstAttempt = JSON.parse(fetch.mock.calls[4][1].body);
  const secondAttempt = JSON.parse(fetch.mock.calls[6][1].body);
  expect(secondAttempt).toMatchObject({
    expected_price_cents: 4200,
    expected_duration_minutes: 50,
  });
  expect(secondAttempt.operation_key).not.toBe(firstAttempt.operation_key);
});

test("permite conferir a reserva e voltar sem cancelar", async () => {
  const item = appointment(1, "Corte", "2027-11-07T05:30:00Z");
  const anotherProfessional = {
    ...appointment(2, item.service_name, item.starts_at),
    professional_name: "Luís",
  };
  const fetch = vi.fn().mockResolvedValue(page([item, anotherProfessional]));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  const action = await screen.findByRole("button", {
    name: /Cancelar agendamento de Corte com Ana/,
  });
  expect(
    screen.getByRole("button", {
      name: /Cancelar agendamento de Corte com Luís/,
    }),
  ).toBeVisible();
  action.focus();
  fireEvent.click(action);
  const dialog = await screen.findByRole("dialog", {
    name: "Cancelar agendamento?",
  });
  expect(within(dialog).getByText("Corte")).toBeInTheDocument();
  expect(within(dialog).getByText(/Ana/)).toBeInTheDocument();
  expect(within(dialog).getByText(/01:30/)).toHaveTextContent("GMT-04:00");
  fireEvent.click(within(dialog).getByRole("button", { name: "Voltar" }));
  await waitFor(() => expect(action).toHaveFocus());
  expect(dialog).not.toHaveAttribute("open");
  expect(fetch).toHaveBeenCalledTimes(1);
});

test("confirma uma vez e remove a reserva das páginas em memória", async () => {
  const first = appointment(1, "Corte", "2027-11-07T05:30:00Z");
  const second = appointment(2, "Barba", "2027-11-07T06:30:00Z");
  const pending = deferredResponse();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([first], "next-page"))
    .mockResolvedValueOnce(page([second]))
    .mockReturnValueOnce(pending.promise);
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  const announcement = screen.getByRole("status", {
    name: "Resultado do cancelamento",
  });
  expect(announcement).toBeEmptyDOMElement();
  changePhone();
  submit();
  const next = await screen.findByRole("button", { name: "Próxima" });
  fireEvent.click(next);
  await screen.findByText("Barba");
  fireEvent.click(screen.getByRole("button", { name: "Anterior" }));
  fireEvent.click(
    screen.getByRole("button", { name: /Cancelar agendamento de Corte/ }),
  );
  const dialog = screen.getByRole("dialog", { name: "Cancelar agendamento?" });
  const confirm = within(dialog).getByRole("button", { name: "Confirmar" });
  fireEvent.click(confirm);
  fireEvent.click(confirm);
  expect(within(dialog).getByRole("button", { name: "Voltar" })).toBeDisabled();
  expect(next).toBeDisabled();
  expect(fetch).toHaveBeenCalledTimes(3);
  expect(fetch.mock.calls[2][0]).toBe(
    "/api/v1/public/establishments/barbearia/appointments/cancel",
  );
  expect(fetch.mock.calls[2][1]).toMatchObject({
    method: "POST",
    credentials: "omit",
    cache: "no-store",
  });
  expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual({
    phone: formattedPhone,
    appointment_id: first.id,
    version: first.version,
  });
  await act(async () => pending.resolve(new Response(null, { status: 204 })));
  expect(announcement).toHaveTextContent("Agendamento cancelado.");
  expect(screen.queryByText("Corte")).not.toBeInTheDocument();
  const results = screen.getByRole("region", {
    name: "Resultados da consulta",
  });
  await waitFor(() => expect(results).toHaveFocus());
  expect(
    screen.getByText("Não há mais agendamentos nesta página."),
  ).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  expect(screen.getByText("Barba")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Anterior" }));
  expect(screen.queryByText("Corte")).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(3);
});

test("descarta as páginas quando a reserva muda enquanto o cancelamento está aberto", async () => {
  const item = appointment(1, "Corte", "2027-11-07T05:30:00Z");
  const updated = { ...item, starts_at: "2027-11-08T14:30:00Z", version: "1" };
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([item], "next-page"))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "appointment_changed",
          message: "erro da API",
          request_id: "req",
        },
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(page([updated]))
    .mockResolvedValueOnce(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Cancelar agendamento de Corte/,
    }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Cancelar agendamento?" }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(await dialog.findByText("Agendamento atualizado")).toBeVisible();
  expect(dialog.getByRole("button", { name: "Confirmar" })).toBeDisabled();
  fireEvent.click(dialog.getByRole("button", { name: "Voltar" }));
  expect(
    screen.queryByRole("button", { name: "Próxima" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: /Cancelar agendamento de Corte/ }),
  ).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(2);
  await waitFor(() =>
    expect(screen.getByLabelText("Telefone com DDD")).toHaveFocus(),
  );
  submit();
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Cancelar agendamento de Corte/,
    }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(await screen.findByText("Agendamento cancelado.")).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual({
    phone: formattedPhone,
  });
  expect(JSON.parse(fetch.mock.calls[3][1].body)).toMatchObject({
    version: updated.version,
  });
});

test.each([
  [409, "cancellation_deadline_passed", "Prazo para cancelamento encerrado"],
  [403, "schedule_unavailable", "Agenda indisponível"],
  [404, "not_found", "Agendamento indisponível"],
] as const)(
  "exibe a recusa %d e preserva a lista consultada",
  async (status, code, title) => {
    const item = appointment(1, "Corte", "2027-11-07T05:30:00Z");
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(page([item]))
      .mockResolvedValueOnce(
        Response.json(
          { code, message: "erro da API", request_id: "req" },
          { status },
        ),
      );
    vi.stubGlobal("fetch", fetch);
    render(<PublicAppointmentLookup slug={slug} />);
    changePhone();
    submit();
    const action = await screen.findByRole("button", {
      name: /Cancelar agendamento de Corte/,
    });
    fireEvent.click(action);
    const dialog = screen.getByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Confirmar" }));
    expect(await within(dialog).findByText(title)).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "Voltar" }));
    expect(action).toBeInTheDocument();
    expect(fetch).toHaveBeenCalledTimes(2);
  },
);

test.each([
  ["3300", "Aguarde 55 minutos antes de tentar novamente."],
  ["61", "Aguarde 1 minuto e 1 segundo antes de tentar novamente."],
  ["20", "Aguarde 20 segundos antes de tentar novamente."],
  [undefined, "Aguarde antes de tentar novamente."],
  ["15.5", "Aguarde antes de tentar novamente."],
] as const)(
  "orienta sobre a espera quando Retry-After é %s",
  async (retryAfter, message) => {
    const item = appointment(1, "Corte", "2027-11-07T05:30:00Z");
    const headers = new Headers();
    if (retryAfter !== undefined) headers.set("Retry-After", retryAfter);
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(page([item]))
      .mockResolvedValueOnce(
        Response.json(
          { code: "rate_limited", message: "erro da API", request_id: "req" },
          { status: 429, headers },
        ),
      );
    vi.stubGlobal("fetch", fetch);
    render(<PublicAppointmentLookup slug={slug} />);
    changePhone();
    submit();
    const action = await screen.findByRole("button", {
      name: /Cancelar agendamento de Corte/,
    });
    fireEvent.click(action);
    const dialog = within(screen.getByRole("dialog"));
    const confirm = dialog.getByRole("button", { name: "Confirmar" });
    fireEvent.click(confirm);
    expect(await dialog.findByText(message)).toBeVisible();
    expect(dialog.getByText("Limite de tentativas atingido")).toBeVisible();
    expect(confirm).toBeEnabled();
    fireEvent.click(dialog.getByRole("button", { name: "Voltar" }));
    expect(action).toBeVisible();
    expect(fetch).toHaveBeenCalledTimes(2);
  },
);

test("permite nova tentativa explícita após falha e exige o 204 para confirmar", async () => {
  const item = appointment(1, "Corte", "2027-11-07T05:30:00Z");
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([item]))
    .mockResolvedValueOnce(Response.json({ unexpected: true }))
    .mockResolvedValueOnce(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  const action = await screen.findByRole("button", {
    name: /Cancelar agendamento de Corte/,
  });
  fireEvent.click(action);
  const dialog = screen.getByRole("dialog");
  const confirm = within(dialog).getByRole("button", { name: "Confirmar" });
  fireEvent.click(confirm);
  expect(
    await within(dialog).findByText("Não foi possível cancelar o agendamento"),
  ).toBeInTheDocument();
  expect(action).toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(2);
  fireEvent.click(confirm);
  await screen.findByText("Agendamento cancelado.");
  expect(fetch).toHaveBeenCalledTimes(3);
});

test("descarta um cancelamento pendente quando a página sai do histórico ativo", async () => {
  const first = appointment(1, "Corte", "2027-11-07T05:30:00Z");
  const second = appointment(2, "Barba", "2027-11-07T06:30:00Z");
  const pending = deferredResponse();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([first]))
    .mockReturnValueOnce(pending.promise)
    .mockResolvedValueOnce(page([second]));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Cancelar agendamento de Corte/,
    }),
  );
  fireEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Confirmar",
    }),
  );
  act(() => window.dispatchEvent(new Event("pagehide")));
  expect(fetch.mock.calls[1][1].signal.aborted).toBe(true);
  expect(screen.getByLabelText("Telefone com DDD")).toHaveValue("");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  changePhone("1100000002");
  submit();
  await screen.findByText("Barba");
  await act(async () => pending.resolve(new Response(null, { status: 204 })));
  expect(screen.getByText("Barba")).toBeVisible();
  expect(screen.queryByText("Agendamento cancelado.")).not.toBeInTheDocument();
});

test("busca apenas após envio explícito e distingue horários locais repetidos", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValue(
      page([
        appointment(1, "Corte", "2027-11-07T05:30:00Z"),
        appointment(2, "Barba", "2027-11-07T06:30:00Z"),
      ]),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);

  changePhone();
  expect(fetch).not.toHaveBeenCalled();
  submit();

  expect(await screen.findByText("Corte")).toBeVisible();
  expect(
    screen.getByRole("region", { name: "Resultados da consulta" }),
  ).toHaveFocus();
  expect(screen.getByText(/01:30.*GMT-04:00/)).toBeVisible();
  expect(screen.getByText(/01:30.*GMT-05:00/)).toBeVisible();
  expect(screen.getAllByText("com Ana")).toHaveLength(2);
  const [path, options] = fetch.mock.calls[0];
  expect(path).toBe(
    "/api/v1/public/establishments/barbearia/appointments/lookup",
  );
  expect(options).toMatchObject({
    credentials: "omit",
    method: "POST",
    redirect: "error",
    cache: "no-store",
  });
  expect(JSON.parse(options.body)).toEqual({ phone: formattedPhone });
});

test("envia o cursor no corpo e revisita páginas carregadas sem nova consulta", async () => {
  const first = appointment(1, "Corte", "2027-11-07T05:30:00Z");
  const second = appointment(2, "Barba", "2027-11-07T06:30:00Z");
  const last = appointment(3, "Lavagem", "2027-11-07T07:30:00Z");
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([first], "segunda-pagina"))
    .mockResolvedValueOnce(page([second], "terceira-pagina"))
    .mockResolvedValueOnce(page([last]));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  expect(await screen.findByText("Barba")).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[1][1].body)).toEqual({
    phone: formattedPhone,
    cursor: "segunda-pagina",
  });
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  expect(await screen.findByText("Lavagem")).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual({
    phone: formattedPhone,
    cursor: "terceira-pagina",
  });
  expect(screen.getByRole("button", { name: "Próxima" })).toBeDisabled();

  fireEvent.click(screen.getByRole("button", { name: "Anterior" }));
  expect(screen.getByText("Barba")).toBeVisible();
  expect(screen.getByText("Página 2")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Anterior" }));
  expect(screen.getByText("Corte")).toBeVisible();
  expect(screen.getByRole("button", { name: "Anterior" })).toBeDisabled();
  expect(
    screen.getByRole("region", { name: "Resultados da consulta" }),
  ).toHaveFocus();
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  expect(screen.getByText("Barba")).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(3);
});

test("repete a página que falhou mesmo depois de voltar a uma página carregada", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      page([appointment(1, "Corte", "2027-11-07T05:30:00Z")], "segunda-pagina"),
    )
    .mockRejectedValueOnce(new Error("Falha fictícia"))
    .mockResolvedValueOnce(
      page([appointment(2, "Barba", "2027-11-07T06:30:00Z")]),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  fireEvent.click(
    await screen.findByRole("button", { name: "Tentar novamente" }),
  );
  expect(await screen.findByText("Barba")).toBeVisible();
  expect(screen.getByText("Página 2")).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual({
    phone: formattedPhone,
    cursor: "segunda-pagina",
  });
});

test("anuncia o carregamento e a lista vazia", async () => {
  const response = deferredResponse();
  const fetch = vi.fn().mockReturnValue(response.promise);
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  expect(screen.getByText("Consultando agendamentos…")).toHaveAttribute(
    "role",
    "status",
  );
  submit();
  expect(fetch).toHaveBeenCalledTimes(1);
  await act(async () => response.resolve(page([])));
  expect(
    screen.getByText("Nenhum próximo agendamento encontrado."),
  ).toHaveAttribute("role", "status");
});

test("cancela a busca de outro telefone e ignora sua resposta atrasada", async () => {
  const delayed = deferredResponse();
  const fetch = vi
    .fn()
    .mockReturnValueOnce(delayed.promise)
    .mockResolvedValueOnce(
      page([appointment(2, "Barba", "2027-11-07T06:30:00Z")]),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  const previousSignal: AbortSignal = fetch.mock.calls[0][1].signal;
  changePhone("1100000002");
  expect(previousSignal.aborted).toBe(true);
  expect(fetch).toHaveBeenCalledTimes(1);
  submit();
  expect(await screen.findByText("Barba")).toBeVisible();

  await act(async () =>
    delayed.resolve(page([appointment(1, "Corte", "2027-11-07T05:30:00Z")])),
  );
  expect(screen.queryByText("Corte")).not.toBeInTheDocument();
  changePhone();
  expect(screen.queryByText("Barba")).not.toBeInTheDocument();
});

test("descarta telefone e requisição ao trocar de perfil ou sair da página", async () => {
  const delayed = deferredResponse();
  const fetch = vi.fn().mockReturnValue(delayed.promise);
  vi.stubGlobal("fetch", fetch);
  const { rerender, unmount } = render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  rerender(<PublicAppointmentLookup slug="outro-perfil" />);
  expect(fetch.mock.calls[0][1].signal.aborted).toBe(true);
  expect(screen.getByLabelText("Telefone com DDD")).toHaveValue("");
  changePhone();
  submit();
  expect(fetch.mock.calls[1][0]).toContain("/outro-perfil/");
  unmount();
  expect(fetch.mock.calls[1][1].signal.aborted).toBe(true);
});

test("apresenta o limite e oferece nova tentativa após falha temporária", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "rate_limited",
          message: "Mensagem da API",
          request_id: "test",
        },
        { status: 429 },
      ),
    )
    .mockRejectedValueOnce(new Error("Falha fictícia"))
    .mockResolvedValueOnce(page([]));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  expect(await screen.findByText("Limite de consultas atingido")).toBeVisible();
  expect(screen.queryByText("Mensagem da API")).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));

  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Não foi possível consultar os agendamentos",
  );
  expect(fetch).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  expect(
    await screen.findByText("Nenhum próximo agendamento encontrado."),
  ).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(3);
});

test("limpa os dados antes de preservar a página no histórico do navegador", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValue(
      page([appointment(1, "Corte", "2027-11-07T05:30:00Z")], "segunda-pagina"),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  expect(await screen.findByText("Corte")).toBeVisible();

  fireEvent(window, new Event("pagehide"));
  expect(screen.queryByText("Corte")).not.toBeInTheDocument();
  expect(screen.getByLabelText("Telefone com DDD")).toHaveValue("");
  expect(
    screen.queryByRole("button", { name: "Próxima" }),
  ).not.toBeInTheDocument();
});

test("leva o foco ao campo quando falta um telefone completo", () => {
  const fetch = vi.fn();
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  submit();
  expect(screen.getByLabelText("Telefone com DDD")).toHaveFocus();
  expect(screen.getByLabelText("Telefone com DDD")).toHaveAccessibleDescription(
    "Informe um telefone com DDD.",
  );
  expect(fetch).not.toHaveBeenCalled();
});

test("mantém o foco no telefone se a pessoa volta ao campo enquanto aguarda uma página", async () => {
  const pending = deferredResponse();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      page([appointment(1, "Corte", "2027-11-07T05:30:00Z")], "segunda-pagina"),
    )
    .mockReturnValueOnce(pending.promise);
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  const next = await screen.findByRole("button", { name: "Próxima" });
  next.focus();
  fireEvent.click(next);
  const phoneField = screen.getByLabelText("Telefone com DDD");
  phoneField.focus();

  await act(async () =>
    pending.resolve(page([appointment(2, "Barba", "2027-11-07T06:30:00Z")])),
  );
  expect(screen.getByText("Barba")).toBeVisible();
  expect(phoneField).toHaveFocus();
});

test("leva o foco aos resultados quando o botão de nova tentativa some durante a consulta", async () => {
  const pending = deferredResponse();
  const fetch = vi
    .fn()
    .mockRejectedValueOnce(new Error("Falha fictícia"))
    .mockReturnValueOnce(pending.promise);
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  const retry = await screen.findByRole("button", { name: "Tentar novamente" });
  retry.focus();
  fireEvent.click(retry);
  expect(retry).not.toBeInTheDocument();

  await act(async () =>
    pending.resolve(page([appointment(1, "Corte", "2027-11-07T05:30:00Z")])),
  );
  expect(
    screen.getByRole("region", { name: "Resultados da consulta" }),
  ).toHaveFocus();
});

test("repete a consulta de horários após falha e pede nova consulta quando o fuso muda", async () => {
  const { item, options, initialAvailability } = reschedulingFixture();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([item]))
    .mockResolvedValueOnce(Response.json(options))
    .mockResolvedValueOnce(new Response(null, { status: 500 }))
    .mockResolvedValueOnce(
      Response.json({ ...initialAvailability, time_zone: "America/Manaus" }),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  fireEvent.click(
    await screen.findByRole("button", { name: /Reagendar Corte com Ana/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Reagendar agendamento" }),
  );
  fireEvent.click(
    await dialog.findByRole("button", { name: "Consultar horários" }),
  );
  expect(await dialog.findByText("Agendamento atualizado")).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(4);
  expect(
    dialog.queryByRole("button", { name: "Consultar horários" }),
  ).not.toBeInTheDocument();
  expect(
    dialog.getByRole("button", { name: "Voltar à consulta" }),
  ).toBeVisible();
  expect(
    dialog.queryByRole("button", { name: "Confirmar" }),
  ).not.toBeInTheDocument();
});
