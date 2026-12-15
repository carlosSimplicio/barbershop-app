import {
  act,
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

const date = "2027-01-04";
const targetDate = "2027-01-05";
const timeZone = "America/Sao_Paulo";
const appointment = {
  id: "reservation",
  professional_id: "professional",
  professional_name: "Lu",
  service_id: "service",
  service_name: "Corte",
  client_name: "Cliente fictício",
  starts_at: `${targetDate}T12:00:00Z`,
  ends_at: `${targetDate}T12:30:00Z`,
  state: "scheduled",
  version: "0",
};
const alert = {
  appointment,
  service_inactive: true,
  professional_inactive: true,
  access_expired: false,
};
const pagination = { limit: 20, offset: 0, has_more: false };
const asOf = `${date}T12:00:00Z`;

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

test("mostra a reserva do período expirado, abre o dia e evita atualizações imediatas", async () => {
  vi.useFakeTimers();
  vi.setSystemTime(Date.parse(asOf));
  const missedDate = "2027-01-03";
  const missed = {
    ...appointment,
    starts_at: `${missedDate}T12:00:00Z`,
    ends_at: `${missedDate}T12:30:00Z`,
  };
  let alertsReads = 0;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = new URL(String(input), "https://example.test");
    if (url.pathname.endsWith("/alerts")) {
      alertsReads++;
      return Response.json({
        time_zone: timeZone,
        ...pagination,
        as_of: asOf,
        items: [
          {
            appointment: missed,
            service_inactive: false,
            professional_inactive: true,
            access_expired: true,
          },
        ],
      });
    }
    if (url.pathname.endsWith("/professionals"))
      return Response.json({ ...pagination, items: [], can_write: true });
    const selectedDate = url.searchParams.get("date") ?? date;
    return Response.json({
      time_zone: timeZone,
      date: selectedDate,
      as_of: asOf,
      ...pagination,
      can_write: true,
      appointments: selectedDate === missedDate ? [missed] : [],
    });
  });
  await act(async () => {
    render(<AgendaWorkspace owner />);
  });
  expect(screen.getByText("Agendamentos para revisar")).toBeVisible();
  await act(() => vi.advanceTimersByTimeAsync(1000));
  expect(alertsReads).toBe(1);
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Ver alertas" }));
  });
  const dialog = within(
    screen.getByRole("dialog", { name: "Alertas da Agenda" }),
  );
  expect(
    dialog.getByText("Horário durante a expiração do acesso"),
  ).toBeVisible();
  await act(async () => {
    fireEvent.click(
      dialog.getByRole("button", { name: /Abrir dia de Cliente fictício/ }),
    );
  });
  expect(screen.getByLabelText("Data")).toHaveValue(missedDate);
  expect(
    screen.getByRole("option", { name: "Lu (Inativo)" }),
  ).toBeInTheDocument();
  expect(screen.getByText(missed.client_name)).toBeVisible();
});

test("mostra as duas causas e abre diretamente a segunda página da reserva em modo somente leitura", async () => {
  const preceding = Array.from({ length: pagination.limit }, (_, index) => ({
    ...appointment,
    id: `earlier-${index}`,
    client_name: `Outra pessoa ${index + 1}`,
    state: "canceled",
  }));
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input) => {
      const url = new URL(String(input), "https://example.test");
      if (url.pathname.endsWith("/alerts")) {
        return Response.json({
          time_zone: timeZone,
          ...pagination,
          as_of: asOf,
          items: [alert],
        });
      }
      if (url.pathname.endsWith("/professionals")) {
        return Response.json({ ...pagination, items: [], can_write: false });
      }
      const selectedDate = url.searchParams.get("date") ?? date;
      const located = url.searchParams.get("appointment_id") === appointment.id;
      return Response.json({
        time_zone: timeZone,
        date: selectedDate,
        as_of: asOf,
        ...pagination,
        offset: located ? pagination.limit : pagination.offset,
        has_more: selectedDate === targetDate && !located,
        can_write: false,
        appointments: located
          ? [appointment]
          : selectedDate === targetDate
            ? preceding
            : [],
      });
    });
  render(<AgendaWorkspace owner />);

  fireEvent.click(await screen.findByRole("button", { name: "Ver alertas" }));
  const alertDialog = within(
    screen.getByRole("dialog", { name: "Alertas da Agenda" }),
  );
  expect(await alertDialog.findByText("Serviço inativo")).toBeVisible();
  expect(alertDialog.getAllByText(appointment.client_name)).toHaveLength(1);
  expect(alertDialog.getByText("Serviço inativo")).toBeVisible();
  expect(alertDialog.getByText("Profissional inativo")).toBeVisible();
  fireEvent.click(
    alertDialog.getByRole("button", { name: /Abrir dia de Cliente fictício/ }),
  );
  const agenda = within(
    screen.getByRole("heading", { name: "Agenda do dia" }).closest("section")!,
  );
  expect(await agenda.findByText(appointment.client_name)).toBeVisible();
  await waitFor(() =>
    expect(
      agenda.getByRole("button", { name: /Histórico de Cliente fictício/ }),
    ).toHaveFocus(),
  );
  expect(agenda.getByText("Página 2")).toBeVisible();
  expect(screen.getByLabelText("Data")).toHaveValue(targetDate);
  expect(screen.getByLabelText("Profissional")).toHaveValue(
    appointment.professional_id,
  );
  expect(
    screen.getByRole("button", { name: "Novo agendamento" }),
  ).toBeDisabled();
  expect(
    fetcher.mock.calls.some(([input]) => {
      const url = new URL(String(input), "https://example.test");
      return (
        url.pathname === "/api/v1/appointments" &&
        url.searchParams.get("date") === targetDate &&
        url.searchParams.get("professional_id") ===
          appointment.professional_id &&
        url.searchParams.get("appointment_id") === appointment.id &&
        !url.searchParams.has("offset")
      );
    }),
  ).toBe(true);
  fireEvent.click(agenda.getByRole("button", { name: "Anterior" }));
  expect(await agenda.findByText(preceding[0].client_name)).toBeVisible();
  expect(agenda.getByText("Página 1")).toBeVisible();
});

test("atualiza os alertas após o cancelamento confirmado na Agenda", async () => {
  let canceled = false;
  let alertsReads = 0;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = new URL(String(input), "https://example.test");
    if (url.pathname.endsWith("/alerts")) {
      alertsReads += 1;
      return Response.json({
        time_zone: timeZone,
        ...pagination,
        as_of: asOf,
        items: canceled ? [] : [alert],
      });
    }
    if (url.pathname.endsWith("/professionals")) {
      return Response.json({ ...pagination, items: [], can_write: true });
    }
    if (init?.method === "POST" && url.pathname.endsWith("/cancellation")) {
      canceled = true;
      return Response.json({
        appointment: { ...appointment, state: "canceled", version: "1" },
        time_zone: timeZone,
        terms: { price_cents: 2000, duration_minutes: 30 },
      });
    }
    return Response.json({
      time_zone: timeZone,
      date: targetDate,
      as_of: asOf,
      ...pagination,
      can_write: true,
      appointments: [appointment],
    });
  });
  render(<AgendaWorkspace owner />);
  expect(
    await screen.findByRole("button", { name: "Ver alertas" }),
  ).toBeVisible();
  fireEvent.click(
    screen.getByRole("button", {
      name: /Cancelar agendamento de Cliente fictício/,
    }),
  );
  const modal = within(
    screen.getByRole("dialog", { name: "Cancelar agendamento" }),
  );
  fireEvent.change(modal.getByLabelText("Justificativa"), {
    target: { value: "Pedido recebido" },
  });
  fireEvent.click(modal.getByRole("button", { name: "Confirmar" }));
  expect(await modal.findByText("Agendamento cancelado")).toBeVisible();
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  await waitFor(() => expect(alertsReads).toBe(2));
  expect(
    screen.queryByRole("button", { name: "Ver alertas" }),
  ).not.toBeInTheDocument();
  expect(screen.getByText("Cancelado")).toBeVisible();
});

test("revalida os alertas ao recuperar o foco e consulta novamente na abertura", async () => {
  let alertsReads = 0;
  let resolved = false;
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = new URL(String(input), "https://example.test");
    if (url.pathname.endsWith("/alerts")) {
      alertsReads += 1;
      return Response.json({
        time_zone: timeZone,
        ...pagination,
        as_of: asOf,
        items: resolved ? [] : [alert],
      });
    }
    if (url.pathname.endsWith("/professionals")) {
      return Response.json({ ...pagination, items: [], can_write: false });
    }
    return Response.json({
      time_zone: timeZone,
      date: targetDate,
      as_of: asOf,
      ...pagination,
      can_write: false,
      appointments: [appointment],
    });
  });
  render(<AgendaWorkspace owner />);
  await screen.findByRole("button", { name: "Ver alertas" });
  fireEvent.focus(window);
  await waitFor(() => expect(alertsReads).toBe(2));
  const button = await screen.findByRole("button", { name: "Ver alertas" });
  fireEvent.click(button);
  const modal = within(
    screen.getByRole("dialog", { name: "Alertas da Agenda" }),
  );
  expect(await modal.findByText("Serviço inativo")).toBeVisible();
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(button).toHaveFocus();
  resolved = true;
  fireEvent.click(button);
  expect(await screen.findByText("Nenhuma reserva afetada.")).toBeVisible();
  expect(alertsReads).toBe(4);
});

test("consulta novamente no início da reserva mesmo quando o relógio do navegador está adiantado", async () => {
  vi.useFakeTimers();
  const browserClock = Date.parse(`${targetDate}T12:01:00Z`);
  const serverClock = Date.parse(`${targetDate}T11:59:59Z`);
  vi.setSystemTime(browserClock);
  let alertsReads = 0;
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = new URL(String(input), "https://example.test");
    if (url.pathname.endsWith("/alerts")) {
      alertsReads += 1;
      const serverNow = serverClock + Date.now() - browserClock;
      return Response.json({
        time_zone: timeZone,
        ...pagination,
        as_of: new Date(serverNow).toISOString(),
        items: serverNow < Date.parse(appointment.starts_at) ? [alert] : [],
      });
    }
    if (url.pathname.endsWith("/professionals")) {
      return Response.json({ ...pagination, items: [], can_write: false });
    }
    return Response.json({
      time_zone: timeZone,
      date: targetDate,
      as_of: asOf,
      ...pagination,
      can_write: false,
      appointments: [appointment],
    });
  });
  await act(async () => {
    render(<AgendaWorkspace owner />);
  });
  expect(screen.getByRole("button", { name: "Ver alertas" })).toBeVisible();
  await act(() => vi.advanceTimersByTimeAsync(1000));
  expect(alertsReads).toBe(2);
  expect(
    screen.queryByRole("button", { name: "Ver alertas" }),
  ).not.toBeInTheDocument();
});

test("preserva o foco e a ação do alerta enquanto a lista é atualizada em segundo plano", async () => {
  let alertsReads = 0;
  let finishRefresh: ((response: Response) => void) | undefined;
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  const alertsPage = (items: unknown[]) =>
    Response.json({ time_zone: timeZone, ...pagination, as_of: asOf, items });
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = new URL(String(input), "https://example.test");
    if (url.pathname.endsWith("/alerts")) {
      alertsReads += 1;
      if (alertsReads === 3)
        return new Promise((resolve) => {
          finishRefresh = resolve;
        });
      return alertsPage([alert]);
    }
    if (url.pathname.endsWith("/professionals")) {
      return Response.json({ ...pagination, items: [], can_write: false });
    }
    return Response.json({
      time_zone: timeZone,
      date: url.searchParams.get("date") ?? date,
      as_of: asOf,
      ...pagination,
      can_write: false,
      appointments: [],
    });
  });
  render(<AgendaWorkspace owner />);
  const trigger = await screen.findByRole("button", { name: "Ver alertas" });
  await act(async () => {
    fireEvent.click(trigger);
  });
  const openDay = screen.getByRole("button", {
    name: /Abrir dia de Cliente fictício/,
  });
  openDay.focus();

  fireEvent.focus(window);
  expect(alertsReads).toBe(3);
  expect(openDay).toBeInTheDocument();
  expect(openDay).toHaveFocus();
  await act(async () =>
    finishRefresh?.(
      alertsPage([
        { ...alert, professional_inactive: false },
        { ...alert, appointment: { ...appointment, id: "other" } },
      ]),
    ),
  );
  expect(
    screen.getAllByRole("button", { name: /Abrir dia de Cliente fictício/ }),
  ).toHaveLength(2);
  expect(openDay).toHaveFocus();

  fireEvent.click(openDay);
  expect(
    screen.queryByRole("dialog", { name: "Alertas da Agenda" }),
  ).not.toBeInTheDocument();
  expect(screen.getByLabelText("Data")).toHaveValue(targetDate);
});
