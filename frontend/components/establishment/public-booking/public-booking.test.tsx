import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import {
  bookingLocalDate,
  type BookingCatalog,
} from "@/lib/establishment/public-booking";

import { PublicBooking } from "./public-booking";

const { refresh } = vi.hoisted(() => ({ refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));

const first = "00000000-0000-4000-8000-000000000001";
const second = "00000000-0000-4000-8000-000000000002";
const firstProfessional = "00000000-0000-4000-8000-000000000003";
const secondProfessional = "00000000-0000-4000-8000-000000000004";
const day = "2027-11-07";
const timezone = "America/New_York";

const catalog: Extract<BookingCatalog, { state: "ready" }> = {
  state: "ready",
  today: day,
  options: {
    time_zone: timezone,
    services: [
      {
        id: first,
        name: "Corte",
        price_cents: 2500,
        duration_minutes: 30,
        professionals: [{ id: firstProfessional, name: "Ana" }],
      },
      {
        id: second,
        name: "Barba",
        price_cents: 1500,
        duration_minutes: 20,
        professionals: [{ id: secondProfessional, name: "Luís" }],
      },
    ],
  },
};

function selectPair() {
  fireEvent.change(screen.getByLabelText("Serviço"), {
    target: { value: first },
  });
  fireEvent.change(screen.getByLabelText("Profissional"), {
    target: { value: firstProfessional },
  });
}

function availability(date: string, ...starts: string[]) {
  return Response.json({
    date,
    time_zone: timezone,
    slots: starts.map((starts_at) => ({
      starts_at,
      ends_at: new Date(Date.parse(starts_at) + 30 * 60 * 1000).toISOString(),
    })),
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
  refresh.mockClear();
});

test("confirms a booking with only the required customer fields", async () => {
  const start = "2027-11-07T14:00:00Z";
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, start))
    .mockResolvedValueOnce(
      Response.json(
        {
          id: first,
          starts_at: start,
          ends_at: "2027-11-07T14:30:00Z",
          time_zone: timezone,
          price_cents: 2500,
          duration_minutes: 30,
          service_name: "Corte",
          professional_name: "Ana",
          rescheduled: false,
        },
        { status: 201 },
      ),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  fireEvent.click(await screen.findByRole("button", { name: /09:00/ }));
  fireEvent.change(screen.getByLabelText("Nome"), {
    target: { value: "Pessoa Fictícia" },
  });
  fireEvent.change(screen.getByLabelText("Telefone"), {
    target: { value: "1100000000" },
  });
  fireEvent.click(
    screen.getByRole("button", { name: "Confirmar agendamento" }),
  );
  expect(await screen.findByText("Agendamento confirmado")).toBeVisible();
  expect(screen.queryByDisplayValue("Pessoa Fictícia")).not.toBeInTheDocument();
  const [path, options] = fetch.mock.calls[1];
  expect(path).toBe("/api/v1/public/establishments/loja/appointments");
  expect(options).toMatchObject({ method: "POST", credentials: "omit" });
  expect(JSON.parse(options.body)).toEqual({
    operation_key: expect.any(String),
    service_id: first,
    professional_id: firstProfessional,
    starts_at: start,
    time_zone: timezone,
    expected_price_cents: 2500,
    expected_duration_minutes: 30,
    name: "Pessoa Fictícia",
    phone: "(11) 0000-0000",
  });
});

async function fillBooking() {
  render(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  fireEvent.click(await screen.findByRole("button", { name: /09:00/ }));
  fireEvent.change(screen.getByLabelText("Nome"), {
    target: { value: "Pessoa Fictícia" },
  });
  fireEvent.change(screen.getByLabelText("Telefone"), {
    target: { value: "1100000000" },
  });
  return screen.getByRole("form", { name: "Confirmar reserva" });
}

test("uses the persisted service, professional and time when a creation retry was rescheduled", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, "2027-11-07T14:00:00Z"))
    .mockRejectedValueOnce(new TypeError("offline"))
    .mockResolvedValueOnce(
      Response.json(
        {
          id: first,
          starts_at: "2027-11-07T16:00:00Z",
          ends_at: "2027-11-07T16:20:00Z",
          time_zone: timezone,
          price_cents: 1500,
          duration_minutes: 20,
          service_name: "Barba",
          professional_name: "Luís",
          rescheduled: true,
        },
        { status: 201 },
      ),
    );
  vi.stubGlobal("fetch", fetch);
  await fillBooking();
  const confirm = screen.getByRole("button", { name: "Confirmar agendamento" });
  fireEvent.click(confirm);
  await waitFor(() => expect(confirm).toBeEnabled());
  fireEvent.click(confirm);
  expect(await screen.findByText("Agendamento confirmado")).toBeVisible();
  expect(screen.getByText("Barba com Luís")).toBeVisible();
  expect(screen.getByText(/11:00/)).toBeVisible();
  expect(screen.getByText(/R\$\s*15,00 · 20 min/)).toBeVisible();
});

function bookingError(code: string, status: number, details: object = {}) {
  return Response.json(
    { code, message: "Erro fictício", request_id: "test", ...details },
    { status },
  );
}

test("blocks a second send and retries a temporary failure with the same key", async () => {
  let fail = () => {};
  const pending = new Promise<Response>((_, reject) => {
    fail = () => reject(new Error("network"));
  });
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, "2027-11-07T14:00:00Z"))
    .mockReturnValueOnce(pending)
    .mockResolvedValueOnce(bookingError("rate_limited", 429));
  vi.stubGlobal("fetch", fetch);
  const form = await fillBooking();
  fireEvent.submit(form);
  fireEvent.submit(form);
  expect(fetch).toHaveBeenCalledTimes(2);
  expect(screen.getByLabelText("Serviço")).toBeDisabled();
  await act(async () => fail());
  expect(await screen.findByText(/Não foi possível confirmar/)).toBeVisible();
  fireEvent.submit(form);
  expect(await screen.findByText(/Limite de tentativas/)).toBeVisible();
  expect(fetch.mock.calls[1][1].body).toBe(fetch.mock.calls[2][1].body);
});

test("retains the draft and key when a response cannot confirm the reservation", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, "2027-11-07T14:00:00Z"))
    .mockResolvedValueOnce(Response.json({ id: first }, { status: 201 }))
    .mockResolvedValueOnce(bookingError("rate_limited", 429));
  vi.stubGlobal("fetch", fetch);
  const form = await fillBooking();
  fireEvent.submit(form);
  expect(await screen.findByText(/Não foi possível confirmar/)).toBeVisible();
  expect(screen.getByLabelText("Nome")).toHaveValue("Pessoa Fictícia");
  expect(screen.queryByText("Agendamento confirmado")).not.toBeInTheDocument();
  fireEvent.submit(form);
  expect(await screen.findByText(/Limite de tentativas/)).toBeVisible();
  expect(fetch.mock.calls[1][1].body).toBe(fetch.mock.calls[2][1].body);
});

test("does not carry a terms conflict to another service at the same time", async () => {
  const start = "2027-11-07T14:00:00Z";
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, start))
    .mockResolvedValueOnce(
      bookingError("terms_changed", 409, {
        current_terms: { price_cents: 3900, duration_minutes: 45 },
        slot_available: true,
      }),
    )
    .mockResolvedValueOnce(availability(day, start));
  vi.stubGlobal("fetch", fetch);
  fireEvent.submit(await fillBooking());
  expect(await screen.findByText(/Confira os novos termos/)).toBeVisible();
  fireEvent.change(screen.getByLabelText("Serviço"), {
    target: { value: second },
  });
  fireEvent.change(screen.getByLabelText("Profissional"), {
    target: { value: secondProfessional },
  });
  fireEvent.click(await screen.findByRole("button", { name: /09:00/ }));
  expect(screen.queryByText(/Confira os novos termos/)).not.toBeInTheDocument();
});

test("preserves the customer draft when reloading updated booking options", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, "2027-11-07T14:00:00Z"))
    .mockResolvedValueOnce(bookingError("time_zone_changed", 409))
    .mockResolvedValueOnce(bookingError("not_found", 404));
  vi.stubGlobal("fetch", fetch);
  const { rerender } = render(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  fireEvent.click(await screen.findByRole("button", { name: /09:00/ }));
  fireEvent.change(screen.getByLabelText("Nome"), {
    target: { value: "Pessoa Fictícia" },
  });
  fireEvent.change(screen.getByLabelText("Telefone"), {
    target: { value: "1100000000" },
  });
  fireEvent.submit(screen.getByRole("form", { name: "Confirmar reserva" }));
  fireEvent.click(
    await screen.findByRole("button", { name: "Atualizar opções" }),
  );
  rerender(
    <PublicBooking
      slug="loja"
      catalog={{
        ...catalog,
        options: { ...catalog.options, time_zone: "America/Chicago" },
      }}
    />,
  );
  expect(screen.getByLabelText("Nome")).toHaveValue("Pessoa Fictícia");
  expect(screen.getByLabelText("Telefone")).toHaveValue("(11) 0000-0000");
  expect(
    screen.getByRole("button", { name: "Confirmar agendamento" }),
  ).toBeDisabled();
});

test("requires a fresh confirmation for new terms and preserves the draft after a slot conflict", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, "2027-11-07T14:00:00Z"))
    .mockResolvedValueOnce(
      bookingError("terms_changed", 409, {
        current_terms: { price_cents: 3900, duration_minutes: 45 },
        slot_available: true,
      }),
    )
    .mockResolvedValueOnce(bookingError("slot_unavailable", 409))
    .mockResolvedValueOnce(availability(day));
  vi.stubGlobal("fetch", fetch);
  const form = await fillBooking();
  fireEvent.submit(form);
  expect(
    await screen.findByText(/Confira os novos termos e confirme novamente/),
  ).toBeVisible();
  expect(screen.getByText(/39,00 · 45 min/)).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(2);
  fireEvent.submit(form);
  expect(
    await screen.findByText("Nenhum horário disponível nesta data."),
  ).toBeVisible();
  expect(screen.getByLabelText("Nome")).toHaveValue("Pessoa Fictícia");
  expect(screen.getByLabelText("Telefone")).toHaveValue("(11) 0000-0000");
  expect(
    screen.getByRole("button", { name: "Confirmar agendamento" }),
  ).toBeDisabled();
  const initial = JSON.parse(fetch.mock.calls[1][1].body);
  const accepted = JSON.parse(fetch.mock.calls[2][1].body);
  expect(accepted.operation_key).not.toBe(initial.operation_key);
  expect(accepted).toMatchObject({
    expected_price_cents: 3900,
    expected_duration_minutes: 45,
  });
});

test("uses current terms after refreshing the catalog in the same time zone", async () => {
  const start = "2027-11-07T14:00:00Z";
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, start))
    .mockResolvedValueOnce(
      bookingError("terms_changed", 409, {
        current_terms: { price_cents: 3900, duration_minutes: 45 },
        slot_available: true,
      }),
    )
    .mockResolvedValueOnce(bookingError("not_found", 404))
    .mockResolvedValueOnce(bookingError("not_found", 404))
    .mockResolvedValueOnce(availability(day, start))
    .mockResolvedValueOnce(bookingError("rate_limited", 429));
  vi.stubGlobal("fetch", fetch);
  const { rerender } = render(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  fireEvent.click(await screen.findByRole("button", { name: /09:00/ }));
  fireEvent.change(screen.getByLabelText("Nome"), {
    target: { value: "Pessoa Fictícia" },
  });
  fireEvent.change(screen.getByLabelText("Telefone"), {
    target: { value: "1100000000" },
  });
  const form = screen.getByRole("form", { name: "Confirmar reserva" });
  fireEvent.submit(form);
  expect(await screen.findByText(/39,00 · 45 min/)).toBeVisible();
  fireEvent.submit(form);
  fireEvent.click(
    await screen.findByRole("button", { name: "Atualizar opções" }),
  );
  rerender(
    <PublicBooking
      slug="loja"
      catalog={{
        ...catalog,
        options: {
          ...catalog.options,
          services: catalog.options.services.map((service) =>
            service.id === first
              ? { ...service, price_cents: 5100, duration_minutes: 60 }
              : service,
          ),
        },
      }}
    />,
  );
  selectPair();
  fireEvent.click(await screen.findByRole("button", { name: /09:00/ }));
  expect(screen.getByText(/51,00 · 60 min/)).toBeVisible();
  expect(screen.getByLabelText("Nome")).toHaveValue("Pessoa Fictícia");
  fireEvent.submit(form);
  expect(await screen.findByText(/Limite de tentativas/)).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[5][1].body)).toMatchObject({
    expected_price_cents: 5100,
    expected_duration_minutes: 60,
  });
});

test("starts a new booking after a retry reports that the reservation was canceled", async () => {
  const start = "2027-11-07T14:00:00Z";
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(availability(day, start))
    .mockResolvedValueOnce(bookingError("internal_error", 500))
    .mockResolvedValueOnce(bookingError("appointment_not_scheduled", 409))
    .mockResolvedValueOnce(availability(day, start))
    .mockResolvedValueOnce(bookingError("slot_unavailable", 409))
    .mockResolvedValueOnce(availability(day));
  vi.stubGlobal("fetch", fetch);
  const form = await fillBooking();
  fireEvent.submit(form);
  expect(
    await screen.findByText(/Tente novamente com os mesmos dados/),
  ).toBeVisible();
  fireEvent.submit(form);
  expect(
    await screen.findByText(/Este agendamento não está mais ativo/),
  ).toBeVisible();
  expect(screen.getByLabelText("Nome")).toHaveValue("Pessoa Fictícia");
  fireEvent.click(await screen.findByRole("button", { name: /09:00/ }));
  fireEvent.submit(form);
  expect(
    await screen.findByText("Nenhum horário disponível nesta data."),
  ).toBeVisible();
  const [lost, replay, fresh] = [1, 2, 4].map(
    (call) => JSON.parse(fetch.mock.calls[call][1].body).operation_key,
  );
  expect(replay).toBe(lost);
  expect(fresh).not.toBe(replay);
});

test("keeps a date beyond the four-digit range out of the API request", async () => {
  const fetch = vi.fn().mockResolvedValue(availability(day));
  vi.stubGlobal("fetch", fetch);
  render(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  expect(
    await screen.findByText("Nenhum horário disponível nesta data."),
  ).toBeVisible();
  const date = screen.getByLabelText("Data");
  fireEvent.change(date, { target: { value: "10000-01-01" } });
  expect(date).toHaveAttribute("aria-invalid", "true");
  expect(fetch).toHaveBeenCalledTimes(1);
});

test("shows a temporary error when an upstream slot is missing its UTC marker", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue(
      Response.json({
        date: day,
        time_zone: timezone,
        slots: [
          { starts_at: "2027-11-07T14:00:00", ends_at: "2027-11-07T14:30:00" },
        ],
      }),
    ),
  );
  render(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  expect(
    await screen.findByText("Não foi possível consultar os horários"),
  ).toBeVisible();
  expect(
    screen.queryByRole("group", { name: "Horários disponíveis" }),
  ).not.toBeInTheDocument();
});

test("narrows professionals, displays terms and clears the slot on service change", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValue(availability(day, "2027-11-07T14:00:00Z"));
  vi.stubGlobal("fetch", fetch);
  render(<PublicBooking slug="loja" catalog={catalog} />);
  expect(screen.getByLabelText("Profissional")).toBeDisabled();
  expect(screen.getByLabelText("Data")).toBeDisabled();
  selectPair();
  expect(screen.getByText(/R\$\s*25,00 · 30 min/)).toBeVisible();
  expect(
    within(screen.getByLabelText("Profissional")).queryByRole("option", {
      name: "Luís",
    }),
  ).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledWith(
    `/api/v1/public/establishments/loja/availability?service_id=${first}&professional_id=${firstProfessional}&date=${day}`,
    expect.objectContaining({ credentials: "omit", cache: "no-store" }),
  );
  const slot = await screen.findByRole("button", { name: /09:00/ });
  fireEvent.click(slot);
  expect(slot).toHaveAttribute("aria-pressed", "true");
  fireEvent.change(screen.getByLabelText("Serviço"), {
    target: { value: second },
  });
  expect(screen.getByLabelText("Profissional")).toHaveValue("");
  expect(
    within(screen.getByLabelText("Profissional")).queryByRole("option", {
      name: "Ana",
    }),
  ).not.toBeInTheDocument();
  expect(
    within(screen.getByLabelText("Profissional")).getByRole("option", {
      name: "Luís",
    }),
  ).toBeInTheDocument();
  expect(slot).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(1);
});

test("cancels the obsolete day lookup and ignores its late result", async () => {
  let finishOld: (response: Response) => void = () => {};
  const old = new Promise<Response>((resolve) => {
    finishOld = resolve;
  });
  const fetch = vi
    .fn()
    .mockReturnValueOnce(old)
    .mockResolvedValueOnce(availability("2027-11-08", "2027-11-08T15:00:00Z"));
  vi.stubGlobal("fetch", fetch);
  render(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  fireEvent.change(screen.getByLabelText("Data"), {
    target: { value: "2027-11-08" },
  });
  expect(fetch.mock.calls[0][1].signal.aborted).toBe(true);
  const current = await screen.findByRole("button", { name: /10:00/ });
  await act(async () => finishOld(availability(day, "2027-11-07T14:00:00Z")));
  expect(current).toBeVisible();
  expect(
    screen.queryByRole("button", { name: /09:00/ }),
  ).not.toBeInTheDocument();
});

test("loads the day in the establishment zone and distinguishes a repeated local hour", async () => {
  expect(bookingLocalDate(new Date("2027-11-08T01:00:00Z"), timezone)).toBe(
    day,
  );
  vi.stubGlobal(
    "fetch",
    vi
      .fn()
      .mockResolvedValue(
        availability(day, "2027-11-07T05:30:00Z", "2027-11-07T06:30:00Z"),
      ),
  );
  render(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  const one = await screen.findByRole("button", { name: /01:30.*GMT.04:00/ });
  const two = screen.getByRole("button", { name: /01:30.*GMT.05:00/ });
  fireEvent.click(two);
  expect(one).toHaveAttribute("aria-pressed", "false");
  expect(two).toHaveAttribute("aria-pressed", "true");
});

test("distinguishes an empty catalog, an empty day, temporary errors and unavailable scheduling", async () => {
  const fetch = vi
    .fn()
    .mockRejectedValueOnce(new Error("temporary"))
    .mockResolvedValueOnce(availability(day))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "schedule_unavailable",
          message: "Indisponível",
          request_id: "test",
        },
        { status: 403 },
      ),
    );
  vi.stubGlobal("fetch", fetch);
  const { rerender } = render(
    <PublicBooking
      slug="loja"
      catalog={{ ...catalog, options: { ...catalog.options, services: [] } }}
    />,
  );
  expect(
    screen.getByText("Nenhum serviço está disponível para agendamento."),
  ).toBeVisible();
  rerender(<PublicBooking slug="loja" catalog={catalog} />);
  selectPair();
  fireEvent.click(
    await screen.findByRole("button", { name: "Tentar novamente" }),
  );
  expect(
    await screen.findByText("Nenhum horário disponível nesta data."),
  ).toBeVisible();
  fireEvent.change(screen.getByLabelText("Data"), {
    target: { value: "2027-11-08" },
  });
  await waitFor(() =>
    expect(screen.getByText("Agenda indisponível")).toBeVisible(),
  );
});
