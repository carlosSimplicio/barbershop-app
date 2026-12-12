import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { AuthProvider } from "@/components/session/auth-provider/auth-provider";
import { configureApiSessionObserver } from "@/lib/api/client";
import type { AuthPrincipal } from "@/lib/auth/session-api/session-api";
import type {
  ServiceRecord,
  ServiceRecordsPage,
} from "@/lib/finance/service-records";

import MyServiceRecordsPage from "./page";

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));

const professionalId = "4bb49346-9b95-419c-a7bd-4a2e2a8728ef";
const serviceId = "29a8a3f1-8d6c-4c1e-9d66-5a8e4b7f2c10";

function session(role: AuthPrincipal["role"], passwordChangeRequired = false) {
  return Response.json({
    user_id: professionalId,
    establishment_id: "076bbdc4-ab97-4e38-8fd6-5af7b0d52daf",
    email: "professional@example.test",
    role,
    password_change_required: passwordChangeRequired,
  } satisfies AuthPrincipal);
}

function record(
  id: string,
  changes: Partial<ServiceRecord> = {},
): ServiceRecord {
  return {
    id,
    professional_id: professionalId,
    professional_name: "Profissional fictícia",
    service_id: serviceId,
    service_name: "Corte",
    occurred_at: "2027-01-04T12:15:00Z",
    completed_at: "2027-01-04T13:00:00Z",
    charged_amount_cents: 4000,
    payment_method: "pix",
    commission_amount_cents: 400,
    ...changes,
  };
}

const appointmentRecord = record("8a7f2d8e-63f4-4b5f-9a0c-1d9b5c0f3e21", {
  appointment_id: "d9c1f1f4-5d9a-4f0e-8a51-0f4c2e7b9a33",
  client_name: "Cliente fictício",
});
const freeWalkIn = record("0c6e7b5a-2f8d-4b9e-8f1a-7d3c5e9b1a42", {
  occurred_at: "2027-01-03T15:00:00Z",
  completed_at: "2027-01-03T15:00:00Z",
  charged_amount_cents: 0,
  payment_method: undefined,
  commission_amount_cents: 0,
});
const voidedWalkIn = record("f1e2d3c4-b5a6-4978-8a9b-0c1d2e3f4a5b", {
  occurred_at: "2027-01-02T15:00:00Z",
  completed_at: "2027-01-02T15:00:00Z",
  voided_at: "2027-01-02T16:00:00Z",
});

function page(changes: Partial<ServiceRecordsPage> = {}): ServiceRecordsPage {
  return {
    start_date: "2027-01-01",
    end_date: "2027-01-04",
    time_zone: "America/Sao_Paulo",
    summary: {
      completed_count: 2,
      revenue_cents: 4000,
      commission_cents: 400,
      average_ticket_cents: 2000,
    },
    service_records: [appointmentRecord, freeWalkIn, voidedWalkIn],
    limit: 20,
    offset: 0,
    has_more: false,
    ...changes,
  };
}

function renderPage() {
  render(
    <AuthProvider>
      <MyServiceRecordsPage />
    </AuthProvider>,
  );
}

function requestedQuery(fetch: ReturnType<typeof vi.spyOn>, call: number) {
  const url = new URL(
    String(fetch.mock.calls[call][0]),
    "https://example.test",
  );
  expect(url.pathname).toBe("/api/v1/service-records");
  return Object.fromEntries(url.searchParams);
}

afterEach(() => {
  configureApiSessionObserver(null);
  replace.mockReset();
  vi.restoreAllMocks();
});

test("mostra o período atual, os indicadores e os atendimentos de cada origem", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(Response.json(page()));
  renderPage();

  const indicators = await screen.findByLabelText("Indicadores do período");
  expect(requestedQuery(fetch, 1)).toEqual({ limit: "20", offset: "0" });
  expect(
    within(indicators)
      .getAllByRole("definition")
      .map((value) => value.textContent),
  ).toEqual(["2", "R$ 40,00", "R$ 4,00", "R$ 20,00"]);
  expect(screen.getByLabelText("Data inicial")).toHaveValue("2027-01-01");
  expect(screen.getByLabelText("Data final")).toHaveValue("2027-01-04");

  const items = within(
    screen.getByRole("list", { name: "Atendimentos do período" }),
  ).getAllByRole("listitem");
  expect(items).toHaveLength(3);
  expect(items[0]).toHaveTextContent("Cliente fictício");
  expect(items[0]).toHaveTextContent("Reserva de 04/01/2027 às 09:15");
  expect(items[0]).toHaveTextContent("Concluído em 04/01/2027 às 10:00");
  expect(items[0]).toHaveTextContent("Valor: R$ 40,00 · Pix");
  expect(items[0]).toHaveTextContent("Comissão: R$ 4,00");
  expect(items[1]).toHaveTextContent("Cliente não identificado");
  expect(items[1]).toHaveTextContent("Sem agendamento");
  expect(items[1]).toHaveTextContent("Atendido em 03/01/2027 às 12:00");
  expect(items[1]).toHaveTextContent("Valor: R$ 0,00");
  expect(items[1]).not.toHaveTextContent("Pix");
  expect(items[0]).toHaveTextContent("Concluído");
  expect(items[2]).toHaveTextContent("Anulado");
  expect(items[2]).not.toHaveTextContent(/Concluído(?! em)/);
  expect(items[2]).toHaveTextContent("Registro financeiro anulado");
  expect(items[2]).toHaveTextContent("Valor desconsiderado: R$ 40,00");
  expect(items[2]).toHaveTextContent("Comissão desconsiderada: R$ 4,00");
  expect(screen.queryByRole("button", { name: /Anular|Corrigir/ })).toBeNull();
});

test("pagina o período atual com as datas exibidas", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(Response.json(page({ has_more: true })))
    .mockResolvedValueOnce(
      Response.json(page({ offset: 20, service_records: [freeWalkIn] })),
    );
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  await screen.findByText("Página 2");
  expect(requestedQuery(fetch, 2)).toEqual({
    start_date: "2027-01-01",
    end_date: "2027-01-04",
    limit: "20",
    offset: "20",
  });
});

test("valida o período antes de consultar e pagina dentro do período escolhido", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(Response.json(page()));
  renderPage();
  await screen.findByLabelText("Indicadores do período");
  const start = screen.getByLabelText("Data inicial");
  const end = screen.getByLabelText("Data final");
  const submit = screen.getByRole("button", { name: "Consultar" });

  fireEvent.change(end, { target: { value: "2026-12-31" } });
  fireEvent.click(submit);
  expect(
    await screen.findByText(
      "Informe uma data final igual ou posterior à inicial.",
    ),
  ).toBeVisible();
  fireEvent.change(start, { target: { value: "2025-01-01" } });
  fireEvent.change(end, { target: { value: "2026-01-02" } });
  fireEvent.click(submit);
  expect(
    await screen.findByText("Informe um período de até 366 dias."),
  ).toBeVisible();
  fireEvent.change(end, { target: { value: "" } });
  fireEvent.click(submit);
  expect(
    await screen.findByText("Informe a data final do período."),
  ).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(2);

  const december = { start_date: "2026-12-01", end_date: "2026-12-31" };
  fetch
    .mockResolvedValueOnce(
      Response.json(
        page({
          ...december,
          service_records: [appointmentRecord],
          has_more: true,
        }),
      ),
    )
    .mockResolvedValueOnce(
      Response.json(
        page({ ...december, service_records: [freeWalkIn], offset: 20 }),
      ),
    );
  fireEvent.change(start, { target: { value: "2026-12-01" } });
  fireEvent.change(end, { target: { value: "2026-12-31" } });
  fireEvent.click(submit);
  await screen.findByText("Cliente fictício");
  expect(requestedQuery(fetch, 2)).toEqual({
    ...december,
    limit: "20",
    offset: "0",
  });

  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  await screen.findByText("Cliente não identificado");
  expect(requestedQuery(fetch, 3)).toEqual({
    ...december,
    limit: "20",
    offset: "20",
  });
  expect(start).toHaveValue("2026-12-01");
});

test("preserva o período após falha e descarta a resposta de uma consulta substituída", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(Response.json(page()))
    .mockResolvedValueOnce(new Response(null, { status: 503 }));
  renderPage();
  await screen.findByLabelText("Indicadores do período");
  const start = screen.getByLabelText("Data inicial");
  const end = screen.getByLabelText("Data final");
  const submit = screen.getByRole("button", { name: "Consultar" });

  fireEvent.change(start, { target: { value: "2026-12-01" } });
  fireEvent.change(end, { target: { value: "2026-12-31" } });
  fireEvent.click(submit);
  expect(
    await screen.findByText("Não foi possível consultar os atendimentos"),
  ).toBeVisible();
  expect(start).toHaveValue("2026-12-01");
  expect(end).toHaveValue("2026-12-31");
  // The last indicators belong to another period and are not shown as current.
  expect(screen.queryByLabelText("Indicadores do período")).toBeNull();

  let resolveReplaced: (response: Response) => void = () => {};
  fetch
    .mockImplementationOnce(
      () => new Promise<Response>((resolve) => (resolveReplaced = resolve)),
    )
    .mockResolvedValueOnce(
      Response.json(
        page({
          start_date: "2026-11-01",
          end_date: "2026-11-30",
          service_records: [freeWalkIn],
        }),
      ),
    );
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  expect(requestedQuery(fetch, 3)).toEqual({
    start_date: "2026-12-01",
    end_date: "2026-12-31",
    limit: "20",
    offset: "0",
  });
  // Another period replaces the slow query before it answers.
  fireEvent.change(start, { target: { value: "2026-11-01" } });
  fireEvent.change(end, { target: { value: "2026-11-30" } });
  fireEvent.click(submit);
  await screen.findByText("Cliente não identificado");
  resolveReplaced(
    Response.json(page({ start_date: "2026-12-01", end_date: "2026-12-31" })),
  );
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(screen.queryByText("Cliente fictício")).toBeNull();
  expect(start).toHaveValue("2026-11-01");
});

test.each([
  [
    "resposta de erro",
    () => Promise.resolve(new Response(null, { status: 503 })),
  ],
  ["falha de rede", () => Promise.reject(new TypeError("Failed to fetch"))],
])(
  "não retoma indicadores anteriores ao tentar novamente após %s",
  async (_, fail) => {
    let resolveRetry: (response: Response) => void = () => {};
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(session("professional"))
      .mockResolvedValueOnce(Response.json(page()))
      .mockImplementationOnce(fail)
      .mockImplementationOnce(
        () => new Promise<Response>((resolve) => (resolveRetry = resolve)),
      );
    renderPage();
    await screen.findByLabelText("Indicadores do período");
    fireEvent.change(screen.getByLabelText("Data inicial"), {
      target: { value: "2026-12-01" },
    });
    fireEvent.change(screen.getByLabelText("Data final"), {
      target: { value: "2026-12-31" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
    fireEvent.click(
      await screen.findByRole("button", { name: "Tentar novamente" }),
    );
    expect(screen.getByText("Carregando atendimentos…")).toBeVisible();
    expect(screen.queryByLabelText("Indicadores do período")).toBeNull();

    resolveRetry(
      Response.json(page({ start_date: "2026-12-01", end_date: "2026-12-31" })),
    );
    expect(
      await screen.findByLabelText("Indicadores do período"),
    ).toHaveAttribute("aria-busy", "false");
  },
);

test("identifica o período dos resultados quando os campos têm datas não consultadas", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(Response.json(page()))
    .mockResolvedValueOnce(Response.json(page()));
  renderPage();
  const consulted = "Período consultado: 01/01/2027 a 04/01/2027";
  expect(await screen.findByText(consulted)).toBeVisible();

  const start = screen.getByLabelText("Data inicial");
  fireEvent.change(start, { target: { value: "2026-11-01" } });
  fireEvent.click(screen.getByRole("button", { name: "Atualizar lista" }));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  await screen.findByText("Cliente fictício");
  expect(start).toHaveValue("2026-11-01");
  expect(screen.getByText(consulted)).toBeVisible();
});

test("mostra indicadores zerados e o estado vazio de um período sem atendimentos", async () => {
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(
      Response.json(
        page({
          summary: {
            completed_count: 0,
            revenue_cents: 0,
            commission_cents: 0,
            average_ticket_cents: 0,
          },
          service_records: [],
        }),
      ),
    );
  renderPage();
  const indicators = await screen.findByLabelText("Indicadores do período");
  expect(
    within(indicators)
      .getAllByRole("definition")
      .map((value) => value.textContent),
  ).toEqual(["0", "R$ 0,00", "R$ 0,00", "R$ 0,00"]);
  expect(
    screen.getByText("Nenhum atendimento concluído neste período."),
  ).toBeVisible();
});

test("marca os indicadores como ocupados e volta à página anterior quando a posterior fica vazia", async () => {
  let resolveEmpty: (response: Response) => void = () => {};
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(Response.json(page({ has_more: true })))
    .mockImplementationOnce(
      () => new Promise<Response>((resolve) => (resolveEmpty = resolve)),
    )
    .mockResolvedValueOnce(Response.json(page()));
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  expect(screen.getByLabelText("Indicadores do período")).toHaveAttribute(
    "aria-busy",
    "true",
  );
  // A correction moved the records out of the period before the next page was read.
  resolveEmpty(Response.json(page({ offset: 20, service_records: [] })));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(4));
  expect(requestedQuery(fetch, 3)).toEqual({
    start_date: "2027-01-01",
    end_date: "2027-01-04",
    limit: "20",
    offset: "0",
  });
  expect(await screen.findByText("Página 1")).toBeVisible();
  expect(screen.getByLabelText("Indicadores do período")).toHaveAttribute(
    "aria-busy",
    "false",
  );
});

test("retira o conteúdo quando a sessão expira", async () => {
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(Response.json(page({ has_more: true })))
    .mockResolvedValueOnce(
      Response.json(
        { code: "authentication_required", message: "Entre novamente." },
        { status: 401 },
      ),
    );
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  await waitFor(() =>
    expect(screen.queryByLabelText("Indicadores do período")).toBeNull(),
  );
  expect(screen.queryByText("Cliente fictício")).toBeNull();
});

test("encaminha para a troca de senha quando ela passa a ser exigida", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(Response.json(page()))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "password_change_required",
          request_id: "test",
          message: "Defina uma nova senha para continuar.",
        },
        { status: 403 },
      ),
    )
    .mockResolvedValueOnce(session("professional", true));
  renderPage();
  await screen.findByText("Cliente fictício");
  fireEvent.click(screen.getByRole("button", { name: "Atualizar lista" }));
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/testes"));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(4));
  expect(String(fetch.mock.calls[3][0])).toContain("/api/v1/auth/me");
  expect(screen.queryByText("Cliente fictício")).toBeNull();
  expect(
    screen.queryByText("Não foi possível consultar os atendimentos"),
  ).toBeNull();
});

test("recusa uma resposta com registros de outro profissional", async () => {
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(
      Response.json(
        page({
          service_records: [
            record(freeWalkIn.id, { professional_id: serviceId }),
          ],
        }),
      ),
    );
  renderPage();
  expect(
    await screen.findByText("Não foi possível consultar os atendimentos"),
  ).toBeVisible();
  expect(screen.queryByLabelText("Indicadores do período")).toBeNull();
});

test("encaminha o proprietário para a própria área", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("owner"));
  renderPage();
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/painel"));
  expect(fetch).toHaveBeenCalledTimes(1);
});
