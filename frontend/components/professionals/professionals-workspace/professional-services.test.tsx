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
  getProfessional,
  listProfessionals,
  updateProfessional,
} from "@/lib/professionals/professionals-api";
import {
  listProfessionalServices,
  setProfessionalService,
} from "@/lib/professionals/professional-services-api";
import type { ApiResult } from "@/lib/api/client";
import {
  getServiceCommission,
  setServiceCommission,
  type ServiceCommission,
} from "@/lib/professionals/commission-api";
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
vi.mock("@/lib/professionals/professional-services-api", () => ({
  listProfessionalServices: vi.fn(),
  setProfessionalService: vi.fn(),
}));
vi.mock("@/lib/professionals/commission-api", () => ({
  getServiceCommission: vi.fn(),
  setServiceCommission: vi.fn(),
}));
const record = {
  id: "professional-id",
  name: "Ana",
  email: "ana@example.test",
  active: true,
};
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(useAuthSession).mockReturnValue({
    state: {
      status: "authenticated",
      principal: { user_id: "owner", establishment_id: "shop", role: "owner" },
    },
  } as ReturnType<typeof useAuthSession>);
  vi.mocked(getProfessional).mockResolvedValue({
    state: "success",
    status: 200,
    data: record,
  });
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
  vi.mocked(listProfessionalServices).mockResolvedValue({
    state: "success",
    status: 200,
    data: {
      professional: record,
      items: [],
      limit: 20,
      offset: 0,
      has_more: false,
      can_write: true,
    },
  });
});

test("serviços abre sobre edição, preserva rascunho e devolve foco sem salvar", async () => {
  render(<ProfessionalsWorkspace />);
  const origin = await screen.findByRole("button", { name: "Editar Ana" });
  origin.focus();
  fireEvent.click(origin);
  const name = await screen.findByLabelText("Nome do profissional");
  fireEvent.change(name, { target: { value: "Nome em edição" } });
  const services = screen.getByRole("button", { name: "Serviços" });
  fireEvent.click(services);
  const upper = await screen.findByRole("dialog", { name: "Serviços de Ana" });
  await within(upper).findByText("Nenhum serviço cadastrado.");
  expect(name).toHaveValue("Nome em edição");
  expect(name).toBeDisabled();
  expect(screen.getByRole("button", { name: "Salvar" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Desativar Ana" })).toBeDisabled();
  fireEvent(upper, new Event("cancel", { bubbles: true, cancelable: true }));
  await waitFor(() => expect(services).toHaveFocus());
  expect(
    screen.getByRole("dialog", { name: "Editar profissional" }),
  ).toBeVisible();
  expect(name).toHaveValue("Nome em edição");
  expect(name).toBeEnabled();
  fireEvent.click(screen.getByRole("button", { name: "Cancelar" }));
  await waitFor(() => expect(origin).toHaveFocus());
  expect(updateProfessional).not.toHaveBeenCalled();
  expect(getProfessional).toHaveBeenCalledOnce();
});

test("consulta serviços de inativo em modo somente leitura", async () => {
  vi.mocked(getProfessional).mockResolvedValue({
    state: "success",
    status: 200,
    data: { ...record, active: false },
  });
  vi.mocked(listProfessionals).mockResolvedValue({
    state: "success",
    status: 200,
    data: {
      items: [{ ...record, active: false }],
      limit: 20,
      offset: 0,
      has_more: false,
      can_write: false,
    },
  });
  render(<ProfessionalsWorkspace />);
  fireEvent.click(await screen.findByRole("button", { name: "Editar Ana" }));
  const services = await screen.findByRole("button", { name: "Serviços" });
  expect(services).toBeEnabled();
  fireEvent.click(services);
  expect(
    await screen.findByRole("dialog", { name: "Serviços de Ana" }),
  ).toBeVisible();
  expect(screen.getByRole("button", { name: "Reativar Ana" })).toBeDisabled();
});

test("salva vínculo sem publicar o nome editado e propaga read_only ao workspace", async () => {
  const offering = {
    id: "offering",
    name: "Corte",
    price_cents: 0,
    duration_minutes: 30,
    active: false,
    associated: false,
  };
  vi.mocked(listProfessionalServices).mockResolvedValue({
    state: "success",
    status: 200,
    data: {
      professional: record,
      items: [offering],
      limit: 20,
      offset: 0,
      has_more: false,
      can_write: true,
    },
  });
  vi.mocked(setProfessionalService)
    .mockResolvedValueOnce({
      state: "success",
      status: 200,
      data: { ...offering, associated: true },
    })
    .mockResolvedValueOnce({
      state: "error",
      status: 403,
      error: { code: "read_only", message: "raw", request_id: "id" },
    });
  render(<ProfessionalsWorkspace />);
  fireEvent.click(await screen.findByRole("button", { name: "Editar Ana" }));
  const name = await screen.findByLabelText("Nome do profissional");
  fireEvent.change(name, { target: { value: "Nome em edição" } });
  fireEvent.click(screen.getByRole("button", { name: "Serviços" }));
  fireEvent.click(
    await screen.findByRole("button", { name: "Associar Corte" }),
  );
  expect(await screen.findByText("Serviço associado")).toBeVisible();
  expect(name).toHaveValue("Nome em edição");
  expect(screen.getByRole("button", { name: "Editar Ana" })).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "Remover Corte" }));
  await waitFor(() =>
    expect(
      screen.getByRole("button", { name: "Remover Corte" }),
    ).toBeDisabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: "Fechar" }));
  expect(screen.getByRole("button", { name: "Salvar" })).toBeDisabled();
  expect(name).toHaveValue("Nome em edição");
  expect(
    screen.getByRole("button", { name: "Adicionar profissional" }),
  ).toBeDisabled();
  expect(updateProfessional).not.toHaveBeenCalled();
  expect(listProfessionals).toHaveBeenCalledOnce();
  expect(listProfessionalServices).toHaveBeenCalledOnce();
});

const haircut = {
  id: "corte",
  name: "Corte",
  price_cents: 1250,
  duration_minutes: 30,
  active: true,
  associated: true,
};
const beard = { ...haircut, id: "barba", name: "Barba" };
const zeroCommission = { type: "percentage", rate_basis_points: 0 } as const;

function serviceCommission(
  commission: ServiceCommission["commission"],
  canWrite = true,
): ApiResult<ServiceCommission> {
  return {
    state: "success",
    status: 200,
    data: {
      commission,
      default_commission: { type: "percentage", rate_basis_points: 1250 },
      can_write: canWrite,
    },
  };
}

function serveCommissionItems(canWrite = true) {
  vi.mocked(listProfessionalServices).mockImplementation(
    async (_, { offset }) => ({
      state: "success",
      status: 200,
      data: {
        professional: record,
        items: offset === 0 ? [haircut] : [haircut, beard],
        limit: 20,
        offset,
        has_more: offset === 0,
        can_write: canWrite,
      },
    }),
  );
}

async function openServices() {
  fireEvent.click(await screen.findByRole("button", { name: "Editar Ana" }));
  await screen.findByLabelText("Nome do profissional");
  fireEvent.click(screen.getByRole("button", { name: "Serviços" }));
  return within(await screen.findByRole("dialog", { name: "Serviços de Ana" }));
}

test("mostra zero como regra própria e volta à padrão sem perder página, foco ou rascunho", async () => {
  serveCommissionItems();
  vi.mocked(getServiceCommission).mockResolvedValue(
    serviceCommission(zeroCommission),
  );
  const pending = Promise.withResolvers<ApiResult<ServiceCommission>>();
  vi.mocked(setServiceCommission).mockReturnValue(pending.promise);
  render(<ProfessionalsWorkspace />);
  const services = await openServices();
  await services.findByText("Página 1");
  fireEvent.click(services.getByRole("button", { name: "Próxima" }));
  await services.findByText("Página 2");
  const name = screen.getByLabelText("Nome do profissional");
  fireEvent.change(name, { target: { value: "Nome em edição" } });
  const origin = services.getByRole("button", { name: "Comissão de Corte" });
  fireEvent.click(origin);
  const dialog = within(
    await screen.findByRole("dialog", { name: "Comissão de Corte" }),
  );
  const type = await dialog.findByLabelText("Tipo de comissão");
  expect(dialog.getByText("Comissão padrão de 12,50%")).toBeVisible();
  expect(type).toHaveValue("percentage");
  expect(dialog.getByLabelText("Percentual (%)")).toHaveValue("0,00");
  fireEvent.change(type, { target: { value: "inherit" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(services.getByRole("button", { name: "Anterior" })).toBeDisabled();
  expect(
    services.getByRole("button", { name: "Remover Corte" }),
  ).toBeDisabled();
  expect(dialog.getByRole("button", { name: "Cancelar" })).toBeDisabled();
  expect(setServiceCommission).toHaveBeenCalledWith(
    record.id,
    haircut.id,
    { commission: null },
    expect.any(AbortSignal),
  );
  await act(async () => pending.resolve(serviceCommission(null)));
  await dialog.findByText("Comissão salva");
  expect(type).toHaveValue("inherit");
  expect(dialog.queryByLabelText("Percentual (%)")).not.toBeInTheDocument();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  await waitFor(() => expect(origin).toHaveFocus());
  expect(services.getByText("Página 2")).toBeVisible();
  expect(name).toHaveValue("Nome em edição");
  expect(updateProfessional).not.toHaveBeenCalled();
  expect(setProfessionalService).not.toHaveBeenCalled();
  expect(listProfessionalServices).toHaveBeenCalledTimes(2);
});

test("preserva o rascunho em falha temporária e exibe a regra específica confirmada após read_only", async () => {
  serveCommissionItems();
  vi.mocked(getServiceCommission).mockResolvedValue(
    serviceCommission(zeroCommission),
  );
  vi.mocked(setServiceCommission)
    .mockRejectedValueOnce(new Error("temporary"))
    .mockResolvedValueOnce({
      state: "error",
      status: 403,
      error: { code: "read_only", message: "raw", request_id: "request" },
    });
  render(<ProfessionalsWorkspace />);
  const services = await openServices();
  fireEvent.click(
    await services.findByRole("button", { name: "Comissão de Corte" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "Comissão de Corte" }),
  );
  const type = await dialog.findByLabelText("Tipo de comissão");
  expect(type).toHaveValue("percentage");
  expect(dialog.getByLabelText("Percentual (%)")).toHaveValue("0,00");
  fireEvent.change(type, { target: { value: "inherit" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await dialog.findByText("Não foi possível salvar a comissão");
  expect(type).toHaveValue("inherit");
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await dialog.findByText("Edição indisponível");
  expect(setServiceCommission).toHaveBeenNthCalledWith(
    2,
    record.id,
    haircut.id,
    { commission: null },
    expect.any(AbortSignal),
  );
  expect(getServiceCommission).toHaveBeenCalledOnce();
  expect(type).toBeDisabled();
  expect(type).toHaveValue("percentage");
  expect(dialog.getByLabelText("Percentual (%)")).toHaveValue("0,00");
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(
    services.getByRole("button", { name: "Remover Corte" }),
  ).toBeDisabled();
  expect(
    screen.getByRole("button", { name: "Adicionar profissional" }),
  ).toBeDisabled();
});

test("consulta comissão específica quando a lista de serviços está em modo somente leitura", async () => {
  serveCommissionItems(false);
  vi.mocked(getServiceCommission).mockResolvedValue(
    serviceCommission(zeroCommission),
  );
  render(<ProfessionalsWorkspace />);
  const services = await openServices();
  fireEvent.click(
    await services.findByRole("button", { name: "Comissão de Corte" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "Comissão de Corte" }),
  );
  const field = await dialog.findByLabelText("Percentual (%)");
  expect(field).toHaveValue("0,00");
  expect(field).toBeDisabled();
  expect(dialog.getByRole("button", { name: "Salvar" })).toBeDisabled();
  expect(setServiceCommission).not.toHaveBeenCalled();
});

test("descarta uma leitura obsoleta ao fechar e selecionar outro serviço", async () => {
  serveCommissionItems();
  const old = Promise.withResolvers<ApiResult<ServiceCommission>>();
  vi.mocked(getServiceCommission)
    .mockReturnValueOnce(old.promise)
    .mockResolvedValueOnce(
      serviceCommission({ type: "fixed", amount_cents: 3000 }),
    );
  render(<ProfessionalsWorkspace />);
  const services = await openServices();
  await services.findByText("Página 1");
  fireEvent.click(services.getByRole("button", { name: "Próxima" }));
  fireEvent.click(
    await services.findByRole("button", { name: "Comissão de Corte" }),
  );
  const first = within(
    await screen.findByRole("dialog", { name: "Comissão de Corte" }),
  );
  const signal = vi.mocked(getServiceCommission).mock.calls[0][2];
  fireEvent.click(first.getByRole("button", { name: "Cancelar" }));
  expect(signal?.aborted).toBe(true);
  fireEvent.click(services.getByRole("button", { name: "Comissão de Barba" }));
  const second = within(
    await screen.findByRole("dialog", { name: "Comissão de Barba" }),
  );
  expect(await second.findByLabelText("Valor fixo (R$)")).toHaveValue("30,00");
  await act(async () => old.resolve(serviceCommission(zeroCommission)));
  expect(second.getByLabelText("Valor fixo (R$)")).toHaveValue("30,00");
  expect(getServiceCommission).toHaveBeenNthCalledWith(
    2,
    record.id,
    beard.id,
    expect.any(AbortSignal),
  );
});
