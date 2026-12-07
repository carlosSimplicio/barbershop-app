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
