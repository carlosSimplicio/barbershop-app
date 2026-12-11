import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { ApiResult } from "@/lib/api/client";
import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import {
  getProfessional,
  getProfessionalDeactivationImpact,
  listProfessionals,
  updateProfessional,
} from "@/lib/professionals/professionals-api";
import { listProfessionalServices } from "@/lib/professionals/professional-services-api";
import {
  getProfessionalWeeklySchedule,
  putProfessionalWeeklySchedule,
  type WeeklySchedule,
} from "@/lib/professionals/weekly-schedule-api";
import { ProfessionalsWorkspace } from "./professionals-workspace";

vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: vi.fn(),
}));
vi.mock("@/lib/professionals/professionals-api", () => ({
  getProfessional: vi.fn(),
  getProfessionalDeactivationImpact: vi.fn(),
  listProfessionals: vi.fn(),
  updateProfessional: vi.fn(),
  createProfessional: vi.fn(),
  deactivateProfessional: vi.fn(),
  reactivateProfessional: vi.fn(),
}));
vi.mock("@/lib/professionals/professional-services-api", () => ({
  listProfessionalServices: vi.fn(),
  setProfessionalService: vi.fn(),
}));
vi.mock("@/lib/professionals/weekly-schedule-api", () => ({
  getProfessionalWeeklySchedule: vi.fn(),
  putProfessionalWeeklySchedule: vi.fn(),
}));

const ana = {
  id: "f8d20d6e-2d32-459e-8e81-dcd8d9ac88ed",
  name: "Ana",
  email: "ana@example.test",
  active: true,
};
const bia = {
  id: "c72e6257-b4ea-4985-9500-5c876f211801",
  name: "Bia",
  email: "bia@example.test",
  active: false,
};
const period = { weekday: 1, start_time: "08:00", end_time: "12:00" };

function list(canWrite: boolean) {
  vi.mocked(listProfessionals).mockResolvedValue({
    state: "success",
    status: 200,
    data: {
      items: [ana, bia],
      limit: 20,
      offset: 0,
      has_more: false,
      can_write: canWrite,
    },
  });
}

function pressEscape(dialog: HTMLElement) {
  fireEvent(dialog, new Event("cancel", { bubbles: true, cancelable: true }));
}

async function openEdit(name: string) {
  fireEvent.click(
    await screen.findByRole("button", { name: `Editar ${name}` }),
  );
  const edit = screen.getByRole("dialog", { name: "Editar profissional" });
  await within(edit).findByLabelText("Nome do profissional");
  return edit;
}

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(useAuthSession).mockReturnValue({
    state: {
      status: "authenticated",
      principal: { user_id: "owner", establishment_id: "shop", role: "owner" },
    },
  } as ReturnType<typeof useAuthSession>);
  list(true);
  vi.mocked(getProfessionalDeactivationImpact).mockResolvedValue({
    state: "success",
    status: 200,
    data: { affected_count: 0 },
  });
  vi.mocked(getProfessional).mockImplementation(async (id) => ({
    state: "success",
    status: 200,
    data: id === ana.id ? ana : bia,
  }));
  vi.mocked(getProfessionalWeeklySchedule).mockImplementation(async (id) => ({
    state: "success",
    status: 200,
    data: {
      professional_id: id,
      time_zone: "America/Sao_Paulo",
      can_write: true,
      periods: [period],
    },
  }));
  vi.mocked(listProfessionalServices).mockResolvedValue({
    state: "success",
    status: 200,
    data: {
      professional: ana,
      items: [],
      limit: 20,
      offset: 0,
      has_more: false,
      can_write: true,
    },
  });
});

afterEach(() => vi.restoreAllMocks());

function blocksPage(
  id: string,
  options: {
    reason?: string;
    canWrite?: boolean;
    view?: "history";
    offset?: number;
    hasMore?: boolean;
  } = {},
) {
  return Response.json({
    professional_id: id,
    time_zone: "America/Sao_Paulo",
    can_write: options.canWrite ?? true,
    limit: 20,
    offset: options.offset ?? 0,
    has_more: options.hasMore ?? false,
    items: options.reason
      ? [
          {
            id: "6fd4d68a-7385-4e71-8cf7-38e901c3df69",
            starts_at: "2030-04-03T13:00:00Z",
            ends_at: "2030-04-03T15:00:00Z",
            status: options.view === "history" ? "ended" : "upcoming",
            reason: options.reason,
          },
        ]
      : [],
  });
}

test("consulta os bloqueios de um inativo em leitura e restaura o foco e o rascunho", async () => {
  const fetch = vi.spyOn(globalThis, "fetch").mockResolvedValue(
    blocksPage(bia.id, {
      reason: "<b>Reunião fictícia</b>",
      canWrite: false,
    }),
  );
  render(<ProfessionalsWorkspace />);
  const edit = await openEdit("Bia");
  const name = within(edit).getByLabelText("Nome do profissional");
  const trigger = within(edit).getByRole("button", { name: "Bloqueios" });
  expect(trigger).toBeEnabled();
  fireEvent.change(name, { target: { value: "Nome em edição" } });
  fireEvent.click(trigger);
  const dialog = screen.getByRole("dialog", { name: "Bloqueios de Bia" });
  const controls = within(dialog);
  expect(await controls.findByText("<b>Reunião fictícia</b>")).toBeVisible();
  expect(controls.getByText(/10:00.*12:00/)).toBeVisible();
  expect(controls.getByText("Modo somente leitura")).toBeVisible();
  expect(fetch.mock.calls[0][0]).toContain(
    `/professionals/${bia.id}/schedule-blocks?`,
  );
  pressEscape(dialog);
  await waitFor(() => expect(trigger).toHaveFocus());
  expect(name).toHaveValue("Nome em edição");
  expect(updateProfessional).not.toHaveBeenCalled();
});

test("permite ao proprietário revisar o bloqueio sem perder os dois rascunhos", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(blocksPage(ana.id, { canWrite: true }))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "appointment_impact",
          message: "Confira o impacto",
          request_id: "test",
          affected_count: 2,
          impact_reference: "test",
        },
        { status: 409 },
      ),
    );
  render(<ProfessionalsWorkspace />);
  const edit = await openEdit("Ana");
  const name = within(edit).getByLabelText("Nome do profissional");
  fireEvent.change(name, { target: { value: "Cadastro em edição" } });
  fireEvent.click(within(edit).getByRole("button", { name: "Bloqueios" }));
  const list = within(screen.getByRole("dialog", { name: "Bloqueios de Ana" }));
  fireEvent.click(await list.findByRole("button", { name: "Novo bloqueio" }));
  const form = within(screen.getByRole("dialog", { name: "Novo bloqueio" }));
  fireEvent.change(form.getByLabelText("Início"), {
    target: { value: "2030-04-03T10:00" },
  });
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-03T12:00" },
  });
  fireEvent.change(form.getByLabelText("Motivo"), {
    target: { value: "Bloqueio em edição" },
  });
  const save = form.getByRole("button", { name: "Salvar" });
  fireEvent.click(save);
  const impact = within(
    await screen.findByRole("dialog", { name: "Agendamentos afetados" }),
  );
  fireEvent.click(impact.getByRole("button", { name: "Voltar" }));
  expect(save).toHaveFocus();
  expect(form.getByLabelText("Motivo")).toHaveValue("Bloqueio em edição");
  expect(name).toHaveValue("Cadastro em edição");
  expect(
    fetch.mock.calls.filter(([, init]) => init?.method === "POST"),
  ).toHaveLength(1);
});

test("trocar filtro e profissional aborta leituras e descarta respostas obsoletas", async () => {
  let resolveUpcoming!: (page: Response) => void;
  let resolveHistory!: (page: Response) => void;
  const fetch = vi.spyOn(globalThis, "fetch").mockImplementation((url) => {
    if (String(url).includes(bia.id))
      return Promise.resolve(blocksPage(bia.id, { reason: "Bloqueio de Bia" }));
    if (String(url).includes("view=history"))
      return new Promise((resolve) => {
        resolveHistory = resolve;
      });
    return new Promise((resolve) => {
      resolveUpcoming = resolve;
    });
  });
  render(<ProfessionalsWorkspace />);
  const edit = await openEdit("Ana");
  fireEvent.click(within(edit).getByRole("button", { name: "Bloqueios" }));
  const dialog = screen.getByRole("dialog", { name: "Bloqueios de Ana" });
  fireEvent.change(within(dialog).getByLabelText("Mostrar"), {
    target: { value: "history" },
  });
  expect(fetch.mock.calls[0][1]?.signal?.aborted).toBe(true);
  expect(fetch.mock.calls[1][0]).toContain("view=history");
  await act(async () =>
    resolveUpcoming(blocksPage(ana.id, { reason: "Vigente obsoleto" })),
  );
  expect(screen.queryByText("Vigente obsoleto")).not.toBeInTheDocument();
  pressEscape(dialog);
  pressEscape(edit);
  const biaEdit = await openEdit("Bia");
  fireEvent.click(within(biaEdit).getByRole("button", { name: "Bloqueios" }));
  expect(await screen.findByText("Bloqueio de Bia")).toBeVisible();
  expect(fetch.mock.calls[1][1]?.signal?.aborted).toBe(true);
  await act(async () =>
    resolveHistory(
      blocksPage(ana.id, { reason: "Histórico obsoleto", view: "history" }),
    ),
  );
  expect(screen.queryByText("Histórico obsoleto")).not.toBeInTheDocument();
});

test("abre a jornada do alvo escolhido e devolve o foco sem perder a edição cadastral", async () => {
  render(<ProfessionalsWorkspace />);
  const edit = await openEdit("Bia");
  const name = within(edit).getByLabelText("Nome do profissional");
  fireEvent.change(name, { target: { value: "Nome em edição" } });
  const trigger = within(edit).getByRole("button", { name: "Jornada" });
  fireEvent.click(trigger);
  const dialog = screen.getByRole("dialog", { name: "Jornada de Bia" });
  expect(await within(dialog).findByDisplayValue("08:00")).toBeVisible();
  expect(getProfessionalWeeklySchedule).toHaveBeenCalledExactlyOnceWith(
    bia.id,
    expect.any(AbortSignal),
  );
  expect(name).toHaveValue("Nome em edição");
  expect(name).toBeDisabled();
  const cancel = within(dialog).getByRole("button", { name: "Cancelar" });
  expect(cancel).toHaveAttribute("data-variant", "secondary");
  fireEvent.click(cancel);
  await waitFor(() => expect(trigger).toHaveFocus());
  expect(name).toBeEnabled();
  expect(name).toHaveValue("Nome em edição");
  expect(getProfessional).toHaveBeenCalledOnce();
  expect(updateProfessional).not.toHaveBeenCalled();
});

test("coordena serviços e estado com a modal de jornada e bloqueia fechamento durante envio", async () => {
  let finish!: (result: ApiResult<WeeklySchedule>) => void;
  vi.mocked(putProfessionalWeeklySchedule).mockReturnValue(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  render(<ProfessionalsWorkspace />);
  const edit = await openEdit("Ana");
  const editControls = within(edit);
  const schedule = editControls.getByRole("button", { name: "Jornada" });
  const services = editControls.getByRole("button", { name: "Serviços" });
  const deactivate = editControls.getByRole("button", {
    name: "Desativar Ana",
  });
  fireEvent.click(services);
  expect(schedule).toBeDisabled();
  pressEscape(await screen.findByRole("dialog", { name: "Serviços de Ana" }));
  await waitFor(() => expect(services).toHaveFocus());
  fireEvent.click(deactivate);
  expect(schedule).toBeDisabled();
  const confirmation = screen.getAllByRole("dialog").at(-1)!;
  pressEscape(confirmation);
  await waitFor(() => expect(deactivate).toHaveFocus());

  fireEvent.click(schedule);
  const dialog = screen.getByRole("dialog", { name: "Jornada de Ana" });
  const controls = within(dialog);
  expect(services).toBeDisabled();
  expect(deactivate).toBeDisabled();
  fireEvent.change(await controls.findByDisplayValue("12:00"), {
    target: { value: "11:00" },
  });
  fireEvent.click(await controls.findByRole("button", { name: "Salvar" }));
  expect(controls.getByRole("button", { name: "Cancelar" })).toBeDisabled();
  expect(controls.getByRole("button", { name: "Fechar modal" })).toBeDisabled();
  pressEscape(dialog);
  expect(dialog).toBeVisible();
  expect(edit).toBeVisible();

  await act(async () =>
    finish({
      state: "error",
      status: 403,
      error: { code: "read_only", message: "raw", request_id: "test" },
    }),
  );
  expect(controls.getByText("Modo somente leitura")).toBeVisible();
  expect(controls.getByRole("button", { name: "Salvar" })).toBeDisabled();
  pressEscape(dialog);
  await waitFor(() => expect(schedule).toHaveFocus());
  expect(
    screen.getByRole("button", { name: "Adicionar profissional" }),
  ).toBeDisabled();
  expect(deactivate).toBeDisabled();
  expect(editControls.getByLabelText("Nome do profissional")).toBeDisabled();
  expect(schedule).toBeEnabled();
});

test("lista somente leitura permite consultar a jornada de profissional inativo", async () => {
  list(false);
  render(<ProfessionalsWorkspace />);
  const edit = await openEdit("Bia");
  const schedule = within(edit).getByRole("button", { name: "Jornada" });
  expect(schedule).toBeEnabled();
  fireEvent.click(schedule);
  const controls = within(
    screen.getByRole("dialog", { name: "Jornada de Bia" }),
  );
  expect(await controls.findByDisplayValue("08:00")).toHaveAttribute(
    "readonly",
  );
  expect(controls.getByRole("button", { name: "Salvar" })).toBeDisabled();
  expect(controls.getByText("Modo somente leitura")).toBeVisible();
  expect(putProfessionalWeeklySchedule).not.toHaveBeenCalled();
});
