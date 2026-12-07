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

import MyWeeklySchedulePage from "./page";

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));

const professionalId = "4bb49346-9b95-419c-a7bd-4a2e2a8728ef";
const path = `/api/v1/professionals/${professionalId}/weekly-schedule`;
const blocksPath = `/api/v1/professionals/${professionalId}/schedule-blocks`;
const period = { weekday: 1, start_time: "08:00", end_time: "12:00" };

function session(role: AuthPrincipal["role"], pending = false) {
  return Response.json({
    user_id: professionalId,
    establishment_id: "076bbdc4-ab97-4e38-8fd6-5af7b0d52daf",
    email: "professional@example.test",
    role,
    password_change_required: pending,
  } satisfies AuthPrincipal);
}

function schedule(canWrite: boolean, endTime = period.end_time) {
  return Response.json({
    professional_id: professionalId,
    time_zone: "America/Sao_Paulo",
    can_write: canWrite,
    periods: [{ ...period, end_time: endTime }],
  });
}

function blocks(
  canWrite: boolean,
  history = false,
  offset = 0,
  hasMore = false,
) {
  return Response.json({
    professional_id: professionalId,
    time_zone: "America/Sao_Paulo",
    can_write: canWrite,
    limit: 20,
    offset,
    has_more: hasMore,
    items: [
      {
        id: "6fd4d68a-7385-4e71-8cf7-38e901c3df69",
        starts_at: "2030-04-03T13:00:00Z",
        ends_at: "2030-04-03T15:00:00Z",
        status: history ? "cancelled" : "upcoming",
        reason: history ? "Bloqueio anterior" : "Folga fictícia",
      },
    ],
  });
}

function renderPage() {
  render(
    <AuthProvider>
      <MyWeeklySchedulePage />
    </AuthProvider>,
  );
}

afterEach(() => {
  configureApiSessionObserver(null);
  replace.mockReset();
  vi.restoreAllMocks();
  document.cookie = "__Secure-barbershop_csrf=; Max-Age=0; Path=/";
});

test("consulta e grava a própria jornada usando a identidade da sessão", async () => {
  document.cookie =
    "__Secure-barbershop_csrf=fixture-csrf; Secure; SameSite=Strict; Path=/";
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(blocks(true))
    .mockResolvedValueOnce(schedule(true))
    .mockResolvedValueOnce(schedule(true, "11:00"));
  renderPage();
  const end = await screen.findByRole("textbox", { name: /Fim do período/ });
  expect(screen.getByRole("heading", { name: "Minha jornada" })).toBeVisible();
  expect(end).toHaveValue("12:00");
  fireEvent.change(end, { target: { value: "11:00" } });
  fireEvent.click(screen.getByRole("button", { name: "Salvar" }));

  expect(await screen.findByText("Jornada salva")).toBeVisible();
  expect(fetch.mock.calls.map(([url]) => url)).toEqual([
    "/api/v1/auth/me",
    `${blocksPath}?view=upcoming&limit=20&offset=0`,
    path,
    path,
  ]);
  const put = fetch.mock.calls[3][1];
  expect(put?.method).toBe("PUT");
  expect(new Headers(put?.headers).get("X-CSRF-Token")).toBe("fixture-csrf");
  expect(JSON.parse(String(put?.body))).toEqual({
    periods: [{ ...period, end_time: "11:00" }],
  });
  expect(replace).not.toHaveBeenCalled();
});

test("confirma o cancelamento das reservas afetadas na edição de um bloqueio próprio", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(blocks(true))
    .mockResolvedValueOnce(schedule(true))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "appointment_impact",
          message: "Confira o impacto",
          request_id: "test",
          affected_count: 1,
          impact_reference: "test",
        },
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(
      Response.json({
        id: "6fd4d68a-7385-4e71-8cf7-38e901c3df69",
        starts_at: "2030-04-03T13:00:00Z",
        ends_at: "2030-04-03T16:00:00Z",
        status: "upcoming",
        reason: "Folga fictícia",
      }),
    );
  renderPage();
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio/ }),
  );
  const form = within(screen.getByRole("dialog", { name: "Editar bloqueio" }));
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-03T13:00" },
  });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  const impact = within(
    await screen.findByRole("dialog", { name: "Agendamentos afetados" }),
  );
  fireEvent.click(impact.getByRole("button", { name: "Cancelar todas" }));
  fireEvent.change(impact.getByLabelText("Justificativa"), {
    target: { value: "Ajuste fictício" },
  });
  fireEvent.click(impact.getByRole("button", { name: "Cancelar todas" }));
  expect(await screen.findByText("Bloqueio atualizado")).toBeVisible();
  const edits = fetch.mock.calls.filter(([, init]) => init?.method === "PATCH");
  expect(edits).toHaveLength(2);
  expect(edits[1][0]).toBe(
    blocksPath + "/6fd4d68a-7385-4e71-8cf7-38e901c3df69",
  );
  expect(JSON.parse(String(edits[1][1]?.body)).impact_confirmation).toEqual({
    reference: "test",
    decision: "cancel_all",
    justification: "Ajuste fictício",
  });
});

test("consulta a própria jornada em modo somente leitura", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(session("professional"))
    .mockResolvedValueOnce(blocks(true))
    .mockResolvedValueOnce(schedule(false));
  renderPage();

  expect(await screen.findByText("Modo somente leitura")).toBeVisible();
  expect(screen.getByDisplayValue("08:00")).toHaveAttribute("readonly");
  expect(screen.getByRole("button", { name: "Salvar" })).toBeDisabled();
  expect(fetch.mock.calls.map(([url]) => url)).toEqual([
    "/api/v1/auth/me",
    `${blocksPath}?view=upcoming&limit=20&offset=0`,
    path,
  ]);
});

test("consulta, tenta novamente e pagina os próprios bloqueios em modo somente leitura", async () => {
  let firstHistory = true;
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (url) => {
      if (url === "/api/v1/auth/me") return session("professional");
      if (url === path) return schedule(true);
      const query = new URL(String(url), "https://example.test").searchParams;
      if (query.get("view") === "history") {
        if (firstHistory) {
          firstHistory = false;
          return new Response(null, { status: 503 });
        }
        const offset = Number(query.get("offset"));
        return blocks(false, true, offset, offset === 0);
      }
      return blocks(false);
    });
  renderPage();
  expect(await screen.findByText("Folga fictícia")).toBeVisible();
  expect(screen.getByText("Modo somente leitura")).toBeVisible();
  fireEvent.change(screen.getByLabelText("Mostrar"), {
    target: { value: "history" },
  });
  fireEvent.click(
    await screen.findByRole("button", { name: "Tentar novamente" }),
  );
  expect(await screen.findByText("Bloqueio anterior")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  await waitFor(() =>
    expect(fetch.mock.calls.at(-1)?.[0]).toBe(
      `${blocksPath}?view=history&limit=20&offset=20`,
    ),
  );
});

test("remove conteúdo protegido se a consulta de bloqueios perde a sessão", async () => {
  vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => {
    if (url === "/api/v1/auth/me") return session("professional");
    if (url === path) return schedule(true);
    return String(url).includes("view=history")
      ? new Response(null, { status: 401 })
      : blocks(true);
  });
  renderPage();
  expect(await screen.findByText("Folga fictícia")).toBeVisible();
  fireEvent.change(screen.getByLabelText("Mostrar"), {
    target: { value: "history" },
  });
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/login"));
  expect(screen.queryByLabelText("Jornada semanal")).not.toBeInTheDocument();
  expect(screen.queryByText("Folga fictícia")).not.toBeInTheDocument();
});

test("bloqueio recusado por expiração também impede salvar a jornada em edição", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (url, init) => {
      if (url === "/api/v1/auth/me") return session("professional");
      if (url === path) return schedule(true);
      if (init?.method === "POST")
        return Response.json(
          { code: "read_only", message: "Remota", request_id: "test" },
          { status: 403 },
        );
      return blocks(true);
    });
  renderPage();
  const weekly = within(
    await screen.findByRole("form", { name: "Jornada semanal" }),
  );
  const weeklyEnd = await weekly.findByRole("textbox", {
    name: /Fim do período/,
  });
  fireEvent.change(weeklyEnd, { target: { value: "11:00" } });
  expect(weekly.getByRole("button", { name: "Salvar" })).toBeEnabled();
  fireEvent.click(await screen.findByRole("button", { name: "Novo bloqueio" }));
  const dialog = within(screen.getByRole("dialog", { name: "Novo bloqueio" }));
  fireEvent.change(dialog.getByLabelText("Início"), {
    target: { value: "2030-04-03T10:00" },
  });
  fireEvent.change(dialog.getByLabelText("Fim"), {
    target: { value: "2030-04-05T16:00" },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByText(/modo somente leitura/)).toBeVisible();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(weekly.getByRole("button", { name: "Salvar" })).toBeDisabled();
  expect(weeklyEnd).toHaveValue("11:00");
  expect(fetch.mock.calls.some(([, init]) => init?.method === "PUT")).toBe(
    false,
  );
});

test.each([
  ["profissional com troca pendente", session("professional", true), "/testes"],
  ["proprietário", session("owner"), "/painel"],
  ["visitante", new Response(null, { status: 401 }), "/login"],
] as const)(
  "impede o acesso direto de %s antes de montar o editor",
  async (_state, response, destination) => {
    const fetch = vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(response);
    renderPage();

    await waitFor(() => expect(replace).toHaveBeenCalledWith(destination));
    expect(
      screen.queryByRole("heading", { name: "Minha jornada" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("form", { name: "Jornada semanal" }),
    ).not.toBeInTheDocument();
    expect(fetch.mock.calls.map(([url]) => url)).toEqual(["/api/v1/auth/me"]);
  },
);
