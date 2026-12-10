import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { AgendaWorkspace } from "./agenda-workspace";

const router = vi.hoisted(() => ({ replace: vi.fn() }));
const reload = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: () => ({ reload }),
}));

afterEach(() => {
  vi.restoreAllMocks();
});

test("exige justificativa e mantém a reserva na Agenda depois do cancelamento confirmado", async () => {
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
  };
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
      return json({
        date,
        time_zone: timeZone,
        appointments: [appointment],
        has_more: false,
        limit: 20,
        offset: 0,
        can_write: true,
      });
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

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
