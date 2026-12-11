import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import {
  listProfessionals,
  getProfessional,
  getProfessionalDeactivationImpact,
  deactivateProfessional,
} from "@/lib/professionals/professionals-api";
import { ProfessionalsWorkspace } from "./professionals-workspace";

vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: vi.fn(),
}));
vi.mock("@/lib/professionals/professionals-api", () => ({
  listProfessionals: vi.fn(),
  createProfessional: vi.fn(),
  getProfessional: vi.fn(),
  getProfessionalDeactivationImpact: vi.fn(),
  updateProfessional: vi.fn(),
  deactivateProfessional: vi.fn(),
}));
const record = {
  id: "ana-id",
  name: "Ana",
  email: "ana@example.test",
  active: true,
};
beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(useAuthSession).mockReturnValue({
    state: {
      status: "authenticated",
      principal: {
        user_id: "owner",
        establishment_id: "shop",
        role: "owner",
        email: "owner@example.test",
        password_change_required: false,
      },
    },
    transitioning: false,
    reload: vi.fn(),
    runAction: vi.fn(),
  } as unknown as ReturnType<typeof useAuthSession>);
  vi.mocked(listProfessionals).mockResolvedValue({
    state: "success",
    status: 200,
    data: {
      items: [record],
      limit: 20,
      offset: 0,
      has_more: false,
      can_write: true,
    },
  });
  vi.mocked(getProfessional).mockResolvedValue(result(true));
  vi.mocked(getProfessionalDeactivationImpact).mockResolvedValue({
    state: "success",
    status: 200,
    data: { affected_count: 1 },
  });
});
test("exige confirmação identificada e permite cancelar sem escrita", async () => {
  render(<ProfessionalsWorkspace />);
  fireEvent.click(await screen.findByRole("button", { name: "Editar Ana" }));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Desativar Ana" })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: "Desativar Ana" }));
  expect(screen.getByText(/sessões serão encerradas/i)).toBeInTheDocument();
  fireEvent.click(
    within(
      screen.getByRole("dialog", { name: "Desativar profissional" }),
    ).getByRole("button", { name: "Cancelar" }),
  );
  expect(screen.getByRole("button", { name: "Desativar Ana" })).toHaveFocus();
  expect(deactivateProfessional).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Fechar modal" }));
  expect(screen.getByRole("button", { name: "Editar Ana" })).toHaveFocus();
});

function result(active: boolean) {
  return {
    state: "success" as const,
    status: 200,
    data: { ...record, active },
  };
}
async function confirmPanel() {
  render(<ProfessionalsWorkspace />);
  fireEvent.click(await screen.findByRole("button", { name: "Editar Ana" }));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Desativar Ana" })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: "Desativar Ana" }));
  expect(
    await screen.findByRole("dialog", { name: "Desativar profissional" }),
  ).toBeVisible();
  expect(
    screen.getByRole("heading", { name: "Desativar profissional" }),
  ).toHaveFocus();
  expect(
    await screen.findByText("1 agendamento futuro será afetado."),
  ).toBeVisible();
}

test("envia uma única desativação e atualiza a lista sem excluir o cadastro", async () => {
  let finish!: (value: ReturnType<typeof result>) => void;
  vi.mocked(deactivateProfessional).mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  await confirmPanel();
  const button = screen.getByRole("button", { name: "Confirmar" });
  fireEvent.click(button);
  fireEvent.click(button);
  expect(deactivateProfessional).toHaveBeenCalledExactlyOnceWith(
    "ana-id",
    expect.any(AbortSignal),
  );
  expect(
    screen.getByRole("button", { name: "Atualizar lista" }),
  ).toBeDisabled();
  expect(
    screen.getByRole("button", { name: "Adicionar profissional" }),
  ).toBeDisabled();
  vi.mocked(getProfessional).mockResolvedValue(result(false));
  await act(async () => finish(result(false)));
  expect(screen.getByRole("list")).toHaveTextContent("Ana");
  expect(screen.getByRole("list")).toHaveTextContent("Inativo");
  expect(screen.getByText("Profissional desativado")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Fechar" }));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Reativar Ana" })).toHaveFocus(),
  );
});

test("erro na desativação permite cancelar ou fechar sem consulta adicional", async () => {
  vi.mocked(deactivateProfessional).mockResolvedValue({
    state: "error",
    status: 500,
    error: { code: "internal_error", message: "raw", request_id: "test" },
  });
  await confirmPanel();
  fireEvent.click(screen.getByRole("button", { name: "Confirmar" }));
  await screen.findByText("Não foi possível desativar o profissional");
  expect(screen.getByRole("button", { name: "Confirmar" })).toBeEnabled();
  expect(
    within(
      screen.getByRole("dialog", { name: "Desativar profissional" }),
    ).getByRole("button", { name: "Cancelar" }),
  ).toBeEnabled();
  expect(
    within(
      screen.getByRole("dialog", { name: "Desativar profissional" }),
    ).getByRole("button", { name: "Fechar modal" }),
  ).toBeEnabled();
  expect(deactivateProfessional).toHaveBeenCalledOnce();
  expect(getProfessional).toHaveBeenCalledOnce();
  expect(getProfessionalDeactivationImpact).toHaveBeenCalledOnce();
  fireEvent.click(
    within(
      screen.getByRole("dialog", { name: "Desativar profissional" }),
    ).getByRole("button", { name: "Fechar modal" }),
  );
  expect(
    screen.queryByRole("dialog", { name: "Desativar profissional" }),
  ).not.toBeInTheDocument();
  expect(
    screen.getByRole("dialog", { name: "Editar profissional" }),
  ).toBeVisible();
});

test("sincroniza estado no editor preservando seu rascunho", async () => {
  vi.mocked(getProfessional)
    .mockResolvedValueOnce(result(true))
    .mockResolvedValue(result(false));
  vi.mocked(deactivateProfessional).mockResolvedValue(result(false));
  render(<ProfessionalsWorkspace />);
  fireEvent.click(await screen.findByRole("button", { name: "Editar Ana" }));

  await waitFor(() =>
    expect(screen.getByLabelText("Nome do profissional")).toBeEnabled(),
  );

  fireEvent.change(screen.getByLabelText("Nome do profissional"), {
    target: { value: "Rascunho" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Desativar Ana" }));
  await screen.findByText("1 agendamento futuro será afetado.");
  fireEvent.click(screen.getByRole("button", { name: "Confirmar" }));

  await screen.findByText("Estado: Inativo");
  expect(screen.getByLabelText("Nome do profissional")).toHaveValue("Rascunho");
  expect(screen.getByRole("list")).not.toHaveTextContent("Rascunho");
});

test("read_only bloqueia todas as escritas sem mostrar mensagem bruta", async () => {
  vi.mocked(deactivateProfessional).mockResolvedValue({
    state: "error",
    status: 403,
    error: { code: "read_only", message: "privado", request_id: "id" },
  });
  await confirmPanel();
  fireEvent.click(screen.getByRole("button", { name: "Confirmar" }));
  await screen.findByText("Modo somente leitura");
  expect(
    screen.getByRole("button", { name: "Adicionar profissional" }),
  ).toBeDisabled();
  expect(screen.getByRole("button", { name: "Confirmar" })).toBeDisabled();
  expect(screen.queryByText("privado")).not.toBeInTheDocument();
});

test("usa resposta da desativação sem recarregar editor e permite fechar a modal", async () => {
  await confirmPanel();
  vi.mocked(getProfessional).mockResolvedValue({
    state: "error",
    status: 404,
    error: { code: "not_found", message: "raw", request_id: "test" },
  });
  vi.mocked(deactivateProfessional).mockResolvedValue(result(false));
  fireEvent.click(screen.getByRole("button", { name: "Confirmar" }));
  await screen.findByText("Profissional desativado");
  expect(getProfessional).toHaveBeenCalledOnce();
  fireEvent.click(screen.getByRole("button", { name: "Fechar" }));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Fechar modal" })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: "Fechar modal" }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(deactivateProfessional).toHaveBeenCalledOnce();
});
