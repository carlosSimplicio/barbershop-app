import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import {
  deactivateProfessional,
  getProfessionalDeactivationImpact,
} from "@/lib/professionals/professionals-api";
import { ProfessionalDeactivationPanel } from "./professional-deactivation-panel";
vi.mock("@/lib/professionals/professionals-api", () => ({
  deactivateProfessional: vi.fn(),
  getProfessional: vi.fn(),
  getProfessionalDeactivationImpact: vi.fn(),
}));

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(getProfessionalDeactivationImpact).mockResolvedValue({
    state: "success",
    status: 200,
    data: { affected_count: 0 },
  });
});

function renderPanel() {
  const onUnauthorized = vi.fn();
  render(
    <ProfessionalDeactivationPanel
      record={{
        id: "id",
        name: "Ana",
        email: "ana@example.test",
        active: true,
      }}
      canWrite
      onClose={vi.fn()}
      onRecordConfirmed={vi.fn()}
      onReadOnly={vi.fn()}
      onUnauthorized={onUnauthorized}
      onBusyChange={vi.fn()}
    />,
  );
  return onUnauthorized;
}

test("aguarda a contagem e permite nova tentativa após uma falha de leitura", async () => {
  vi.mocked(getProfessionalDeactivationImpact).mockResolvedValueOnce({
    state: "error",
    status: 503,
    error: { code: "internal_error", message: "privado", request_id: "id" },
  });
  renderPanel();
  const confirm = screen.getByRole("button", { name: "Confirmar" });
  expect(confirm).toBeDisabled();
  expect(
    await screen.findByText("Não foi possível consultar o impacto"),
  ).toBeVisible();
  fireEvent.click(confirm);
  expect(deactivateProfessional).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  const status = screen.getByRole("status");
  expect(
    await screen.findByText("0 agendamentos futuros serão afetados."),
  ).toBeVisible();
  expect(screen.getByRole("status")).toBe(status);
  expect(status).toHaveTextContent("0 agendamentos futuros serão afetados.");
  expect(confirm).toBeEnabled();
});

test.each([
  [401, "authentication_required"],
  [404, "professional_not_found"],
])("trata recusa %s sem usar texto bruto", async (status, code) => {
  vi.mocked(deactivateProfessional).mockResolvedValue({
    state: "error",
    status,
    error: { code, message: "privado", request_id: "id" },
  });
  const onUnauthorized = renderPanel();
  await screen.findByText("0 agendamentos futuros serão afetados.");
  fireEvent.click(screen.getByRole("button", { name: "Confirmar" }));
  if (status === 401)
    await waitFor(() => expect(onUnauthorized).toHaveBeenCalledOnce());
  else
    expect(
      await screen.findByText("Profissional não encontrado"),
    ).toBeInTheDocument();
  expect(screen.queryByText("privado")).not.toBeInTheDocument();
});
