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
import type { ApiResult } from "@/lib/api/client";
import {
  getDefaultCommission,
  setDefaultCommission,
  type CommissionRule,
  type DefaultCommission,
} from "@/lib/professionals/commission-api";
import {
  getProfessional,
  listProfessionals,
  updateProfessional,
} from "@/lib/professionals/professionals-api";
import { ProfessionalsWorkspace } from "./professionals-workspace";

vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: vi.fn(),
}));
vi.mock("@/lib/professionals/professionals-api", () => ({
  getProfessional: vi.fn(),
  listProfessionals: vi.fn(),
  updateProfessional: vi.fn(),
  createProfessional: vi.fn(),
  deactivateProfessional: vi.fn(),
  reactivateProfessional: vi.fn(),
}));
vi.mock("@/lib/professionals/commission-api", () => ({
  getDefaultCommission: vi.fn(),
  setDefaultCommission: vi.fn(),
}));

const professional = {
  id: "professional",
  name: "Ana",
  email: "ana@example.test",
  active: true,
};
const initial = { type: "percentage", rate_basis_points: 2000 } as const;

function session(userId: string) {
  return {
    state: {
      status: "authenticated",
      principal: { user_id: userId, establishment_id: "shop", role: "owner" },
    },
  } as ReturnType<typeof useAuthSession>;
}

function confirmed(
  commission: CommissionRule,
  canWrite = true,
): ApiResult<DefaultCommission> {
  return {
    state: "success",
    status: 200,
    data: { commission, can_write: canWrite },
  };
}

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(useAuthSession).mockReturnValue(session("owner"));
  vi.mocked(getProfessional).mockResolvedValue({
    state: "success",
    status: 200,
    data: professional,
  });
  vi.mocked(listProfessionals).mockResolvedValue({
    state: "success",
    status: 200,
    data: {
      items: [professional],
      limit: 20,
      offset: 0,
      has_more: false,
      can_write: true,
    },
  });
  vi.mocked(getDefaultCommission).mockResolvedValue(confirmed(initial));
});

async function openCommission() {
  fireEvent.click(await screen.findByRole("button", { name: "Editar Ana" }));
  const name = await screen.findByLabelText("Nome do profissional");
  fireEvent.change(name, { target: { value: "Nome em edição" } });
  const origin = screen.getByRole("button", { name: "Comissão padrão" });
  fireEvent.click(origin);
  const dialog = within(
    await screen.findByRole("dialog", { name: "Comissão padrão de Ana" }),
  );
  return { dialog, name, origin };
}

test("carrega e grava percentual, valor fixo e zero sem salvar o nome em edição", async () => {
  vi.mocked(setDefaultCommission)
    .mockResolvedValueOnce(
      confirmed({ type: "percentage", rate_basis_points: 1250 }),
    )
    .mockResolvedValueOnce(confirmed({ type: "fixed", amount_cents: 3750 }))
    .mockResolvedValueOnce(
      confirmed({ type: "percentage", rate_basis_points: 0 }),
    );
  render(<ProfessionalsWorkspace />);
  const { dialog, name, origin } = await openCommission();
  const rate = await dialog.findByLabelText("Percentual (%)");
  expect(rate).toHaveValue("20,00");
  expect(getDefaultCommission).toHaveBeenCalledWith(
    professional.id,
    expect.any(AbortSignal),
  );
  const save = dialog.getByRole("button", { name: "Salvar" });
  fireEvent.change(rate, { target: { value: "12,50" } });
  fireEvent.click(save);
  await dialog.findByText("Comissão salva");
  expect(setDefaultCommission).toHaveBeenNthCalledWith(
    1,
    professional.id,
    { commission: { type: "percentage", rate_basis_points: 1250 } },
    expect.any(AbortSignal),
  );

  const type = dialog.getByLabelText("Tipo de comissão");
  fireEvent.change(type, { target: { value: "fixed" } });
  const fixed = dialog.getByLabelText("Valor fixo (R$)");
  fireEvent.change(fixed, { target: { value: "37,25" } });
  fireEvent.click(save);
  await waitFor(() => expect(fixed).toHaveValue("37,50"));
  expect(setDefaultCommission).toHaveBeenNthCalledWith(
    2,
    professional.id,
    { commission: { type: "fixed", amount_cents: 3725 } },
    expect.any(AbortSignal),
  );

  fireEvent.change(type, { target: { value: "percentage" } });
  fireEvent.change(dialog.getByLabelText("Percentual (%)"), {
    target: { value: "0" },
  });
  fireEvent.click(save);
  await waitFor(() =>
    expect(dialog.getByLabelText("Percentual (%)")).toHaveValue("0,00"),
  );
  expect(setDefaultCommission).toHaveBeenNthCalledWith(
    3,
    professional.id,
    { commission: { type: "percentage", rate_basis_points: 0 } },
    expect.any(AbortSignal),
  );

  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  await waitFor(() => expect(origin).toHaveFocus());
  expect(name).toHaveValue("Nome em edição");
  expect(updateProfessional).not.toHaveBeenCalled();
});

test("consulta a regra sem liberar escrita após expirar o trial", async () => {
  vi.mocked(getDefaultCommission).mockResolvedValue(confirmed(initial, false));
  render(<ProfessionalsWorkspace />);
  const { dialog } = await openCommission();
  expect(await dialog.findByLabelText("Percentual (%)")).toBeDisabled();
  expect(dialog.getByRole("button", { name: "Salvar" })).toBeDisabled();
  expect(setDefaultCommission).not.toHaveBeenCalled();
});

test("bloqueia envio simultâneo e preserva o rascunho para nova tentativa explícita", async () => {
  const pending = Promise.withResolvers<ApiResult<DefaultCommission>>();
  vi.mocked(setDefaultCommission)
    .mockReturnValueOnce(pending.promise)
    .mockResolvedValueOnce(
      confirmed({ type: "percentage", rate_basis_points: 1250 }),
    );
  render(<ProfessionalsWorkspace />);
  const { dialog } = await openCommission();
  const rate = await dialog.findByLabelText("Percentual (%)");
  fireEvent.change(rate, { target: { value: "12,50" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(dialog.getByRole("button", { name: "Salvando…" })).toBeDisabled();
  expect(dialog.getByRole("button", { name: "Cancelar" })).toBeDisabled();
  await act(async () => pending.reject(new Error("temporary")));
  await dialog.findByText("Não foi possível salvar a comissão");
  expect(rate).toHaveValue("12,50");
  expect(setDefaultCommission).toHaveBeenCalledOnce();
  expect(getDefaultCommission).toHaveBeenCalledOnce();
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await dialog.findByText("Comissão salva");
  expect(setDefaultCommission).toHaveBeenCalledTimes(2);
});

test("volta à comissão padrão confirmada e propaga read_only ao painel", async () => {
  vi.mocked(setDefaultCommission).mockResolvedValue({
    state: "error",
    status: 403,
    error: { code: "read_only", message: "raw", request_id: "request" },
  });
  render(<ProfessionalsWorkspace />);
  const { dialog, name } = await openCommission();
  const rate = await dialog.findByLabelText("Percentual (%)");
  fireEvent.change(rate, { target: { value: "12,50" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await dialog.findByText("Edição indisponível");
  expect(rate).toBeDisabled();
  expect(rate).toHaveValue("20,00");
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(name).toBeDisabled();
  expect(
    screen.getByRole("button", { name: "Adicionar profissional" }),
  ).toBeDisabled();
});

test("descarta leituras ao trocar de identidade e retira dados no 401 vigente", async () => {
  const old = Promise.withResolvers<ApiResult<DefaultCommission>>();
  const unauthorized: ApiResult<DefaultCommission> = {
    state: "error",
    status: 401,
    error: {
      code: "authentication_required",
      message: "",
      request_id: "request",
    },
  };
  vi.mocked(getDefaultCommission)
    .mockReturnValueOnce(old.promise)
    .mockResolvedValueOnce(unauthorized);
  const { rerender } = render(<ProfessionalsWorkspace />);
  await openCommission();
  const signal = vi.mocked(getDefaultCommission).mock.calls[0][1];
  vi.mocked(useAuthSession).mockReturnValue(session("other-owner"));
  rerender(<ProfessionalsWorkspace />);
  expect(signal?.aborted).toBe(true);
  await act(async () => old.resolve(unauthorized));
  expect(
    await screen.findByRole("button", { name: "Editar Ana" }),
  ).toBeVisible();
  await openCommission();
  await waitFor(() =>
    expect(
      screen.queryByRole("button", { name: "Editar Ana" }),
    ).not.toBeInTheDocument(),
  );
});
