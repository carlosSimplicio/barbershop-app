import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { AgendaWorkspace } from "./agenda-workspace";

const router = vi.hoisted(() => ({ replace: vi.fn() }));
const reload = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: () => ({ reload }),
}));

const professionalId = "f6337390-13be-4cb7-a088-bbb071102954";
const otherProfessionalId = "1eb8ab91-eda6-49e1-9d9e-93f3cefbd354";
const serviceId = "1f5bc481-756f-425e-b5af-dfc103de1ba4";
const otherServiceId = "4ea7c447-a264-4e75-9f6c-ad897253d719";
const date = "2027-01-04";
const nextDay = "2027-01-05";
const timeZone = "America/Sao_Paulo";
const terms = { price_cents: 1500, duration_minutes: 30 };
const appointment = {
  id: "ba77e58b-ede5-44e7-8a1c-4ebda3df9ebb",
  professional_id: professionalId,
  professional_name: "Lu",
  service_id: serviceId,
  service_name: "Corte",
  client_name: "Cliente fictício",
  starts_at: `${date}T12:00:00Z`,
  ends_at: `${date}T12:30:00Z`,
  state: "scheduled",
  version: "1",
};

afterEach(() => {
  vi.restoreAllMocks();
});

test("profissional troca serviço e dia, repete a tentativa e vê a reserva sair do dia original", async () => {
  const submitted: Array<{
    operation_key: string;
    service_id: string;
    professional_id: string;
    version: string;
    expected_price_cents: number;
  }> = [];
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input, init) => {
      const url = path(input);
      if (url.pathname.endsWith("/options")) return json(options(false));
      if (url.pathname.endsWith("/availability"))
        return json(hours(url.searchParams.get("date") ?? date));
      if (init?.method === "POST") {
        submitted.push(JSON.parse(String(init.body)));
        if (submitted.length === 1) return error("internal_error", 503);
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
        return json({
          appointment: {
            ...appointment,
            service_id: otherServiceId,
            service_name: "Barba",
            version: "2",
            ...hours(nextDay).slots[0],
          },
          terms: { ...terms, price_cents: 1800 },
          time_zone: timeZone,
        });
      }
      return json(agenda([appointment]));
    });
  render(<AgendaWorkspace owner={false} professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Reagendar Cliente fictício.*09:00/,
    }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Reagendar agendamento" }),
  );
  expect(
    dialog.getByText(/Cliente fictício.*04\/01\/2027.*09:00/),
  ).toBeInTheDocument();
  expect(
    await dialog.findByRole("option", { name: "Barba" }),
  ).toBeInTheDocument();
  expect(dialog.queryByLabelText("Profissional")).not.toBeInTheDocument();
  expect(dialog.queryByLabelText("Telefone")).not.toBeInTheDocument();
  fireEvent.change(dialog.getByLabelText("Serviço"), {
    target: { value: otherServiceId },
  });
  fireEvent.change(dialog.getByLabelText("Data do agendamento"), {
    target: { value: nextDay },
  });
  fireEvent.click(await dialog.findByRole("button", { name: /09:00/ }));
  const save = dialog.getByRole("button", { name: "Reagendar" });
  fireEvent.click(save);
  expect(
    await dialog.findByText("Não foi possível reagendar."),
  ).toBeInTheDocument();
  expect(dialog.getByLabelText("Data do agendamento")).toHaveValue(nextDay);
  fireEvent.click(save);
  expect(
    await dialog.findByText("Confira o preço e a duração atualizados."),
  ).toBeInTheDocument();
  expect(dialog.getByText(/18,00/)).toBeInTheDocument();
  expect(submitted).toHaveLength(2);
  expect(submitted[0].operation_key).toBe(submitted[1].operation_key);
  fireEvent.click(save);
  expect(await dialog.findByText("Agendamento reagendado")).toBeInTheDocument();
  expect(dialog.getByText(/05\/01\/2027.*09:00/)).toBeInTheDocument();
  expect(submitted[2]).toMatchObject({
    professional_id: professionalId,
    service_id: otherServiceId,
    version: "1",
    expected_price_cents: 1800,
  });
  expect(
    fetcher.mock.calls.some(([input]) => {
      const request = path(input);
      return (
        request.pathname.endsWith("/availability") &&
        request.searchParams.get("date") === nextDay &&
        request.searchParams.get("appointment_id") === appointment.id &&
        request.searchParams.get("version") === "1"
      );
    }),
  ).toBe(true);
  expect(screen.getByLabelText("Data")).toHaveValue(date);
  expect(
    screen.getByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeInTheDocument();
});

test("proprietário escolhe o profissional e pode atualizar a versão obsoleta da reserva", async () => {
  let agendaReads = 0;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = path(input);
    if (url.pathname.endsWith("/alerts")) {
      return json({
        time_zone: timeZone,
        as_of: `${date}T00:00:00Z`,
        items: [],
        limit: 20,
        offset: 0,
        has_more: false,
      });
    }
    if (url.pathname.endsWith("/options")) return json(options(true));
    if (url.pathname.endsWith("/professionals"))
      return json({
        limit: 20,
        offset: 0,
        has_more: false,
        can_write: true,
        items: [],
      });
    if (url.pathname.endsWith("/availability")) {
      if (url.searchParams.get("professional_id") === otherProfessionalId)
        return error("appointment_changed", 409);
      return json(hours(date));
    }
    agendaReads += 1;
    return json(agenda([{ ...appointment, version: String(agendaReads) }]));
  });
  render(<AgendaWorkspace owner />);
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Reagendar Cliente fictício.*09:00/,
    }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Reagendar agendamento" }),
  );
  expect(
    await dialog.findByRole("option", { name: "Ana" }),
  ).toBeInTheDocument();
  fireEvent.change(dialog.getByLabelText("Profissional"), {
    target: { value: otherProfessionalId },
  });
  expect(await dialog.findByText("O agendamento mudou.")).toBeInTheDocument();
  expect(dialog.getByRole("button", { name: "Reagendar" })).toBeDisabled();
  fireEvent.click(dialog.getByRole("button", { name: "Atualizar agenda" }));
  await waitFor(() => expect(agendaReads).toBe(2));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

test("volta à página anterior ao reagendar a última reserva da página atual", async () => {
  const firstPage = Array.from({ length: 20 }, (_, index) => ({
    ...appointment,
    id: `earlier-${index}`,
    client_name: `Cliente anterior ${index}`,
    state: "canceled",
  }));
  let moved = false;
  const offsets: number[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = path(input);
    if (url.pathname.endsWith("/options")) return json(options(false));
    if (url.pathname.endsWith("/availability"))
      return json(hours(url.searchParams.get("date") ?? date));
    if (init?.method === "POST") {
      moved = true;
      return json({
        appointment: {
          ...appointment,
          version: "2",
          ...hours(nextDay).slots[0],
        },
        terms,
        time_zone: timeZone,
      });
    }
    const offset = Number(url.searchParams.get("offset"));
    offsets.push(offset);
    return offset === 0
      ? json({ ...agenda(firstPage), has_more: !moved })
      : json({ ...agenda(moved ? [] : [appointment]), offset });
  });
  render(<AgendaWorkspace owner={false} professionalId={professionalId} />);
  expect(await screen.findByText("Cliente anterior 0")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  fireEvent.click(
    await screen.findByRole("button", {
      name: /Reagendar Cliente fictício.*09:00/,
    }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Reagendar agendamento" }),
  );
  expect(
    await dialog.findByRole("option", { name: "Corte" }),
  ).toBeInTheDocument();
  fireEvent.change(dialog.getByLabelText("Data do agendamento"), {
    target: { value: nextDay },
  });
  fireEvent.click(await dialog.findByRole("button", { name: /09:00/ }));
  fireEvent.click(dialog.getByRole("button", { name: "Reagendar" }));
  expect(await dialog.findByText("Agendamento reagendado")).toBeInTheDocument();
  fireEvent.click(dialog.getByRole("button", { name: "Fechar" }));
  expect(await screen.findByText("Cliente anterior 0")).toBeInTheDocument();
  expect(screen.getByText("Página 1")).toBeInTheDocument();
  expect(offsets).toEqual([0, 20, 20, 0]);
});

function path(input: RequestInfo | URL) {
  return new URL(String(input), "https://example.test");
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function error(code: string, status: number) {
  return json({ code, request_id: "test", message: "Falha." }, status);
}

function agenda(appointments: (typeof appointment)[]) {
  return {
    date,
    as_of: `${date}T00:00:00Z`,
    time_zone: timeZone,
    appointments,
    limit: 20,
    offset: 0,
    has_more: false,
    can_write: true,
  };
}

function options(owner: boolean) {
  const professionals = [{ id: professionalId, name: "Lu" }];
  if (owner) professionals.push({ id: otherProfessionalId, name: "Ana" });
  return {
    time_zone: timeZone,
    services: [
      { id: serviceId, name: "Corte", ...terms, professionals },
      { id: otherServiceId, name: "Barba", ...terms, professionals },
    ],
  };
}

function hours(day: string) {
  return {
    date: day,
    time_zone: timeZone,
    terms,
    slots: [{ starts_at: `${day}T12:00:00Z`, ends_at: `${day}T12:30:00Z` }],
  };
}
