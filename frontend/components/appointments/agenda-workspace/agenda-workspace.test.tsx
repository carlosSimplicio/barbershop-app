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
  expect(screen.getByText("00:15 GMT")).toBeInTheDocument();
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
  expect(screen.getByText("Carregando agendamentos…")).toBeInTheDocument();
  expect(finishFirst).toBeDefined();

  fireEvent.change(screen.getByLabelText("Data"), {
    target: { value: "2027-11-01" },
  });
  expect(
    await screen.findByText("Nenhum agendamento neste dia."),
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
