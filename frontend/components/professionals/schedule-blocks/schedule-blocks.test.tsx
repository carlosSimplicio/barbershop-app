import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type {
  ScheduleBlock,
  ScheduleBlocksPage,
} from "@/lib/professionals/schedule-blocks-api";
import { ScheduleBlocks } from "./schedule-blocks";

const professionalId = "243d1a6b-646f-494a-851f-ebe334d8fe03";
const block: ScheduleBlock = {
  id: "12f781ce-786c-4a78-8313-953050110d44",
  starts_at: "2030-04-03T13:00:00Z",
  ends_at: "2030-04-05T19:00:00Z",
  status: "upcoming",
  reason: "Folga fictícia",
};

function page(items: ScheduleBlock[] = [], canWrite = true) {
  return Response.json({
    professional_id: professionalId,
    time_zone: "America/Sao_Paulo",
    can_write: canWrite,
    items,
    limit: 20,
    offset: 0,
    has_more: false,
  } satisfies ScheduleBlocksPage);
}

afterEach(() => {
  vi.restoreAllMocks();
  document.cookie = "__Secure-barbershop_csrf=; Max-Age=0; Path=/";
});

test("identifica o deslocamento zero quando o mesmo minuto ocorre duas vezes", async () => {
  vi.spyOn(globalThis, "fetch").mockImplementationOnce(async () =>
    Response.json({ ...(await page().json()), time_zone: "Europe/London" }),
  );
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(await screen.findByRole("button", { name: "Novo bloqueio" }));
  const dialog = within(screen.getByRole("dialog", { name: "Novo bloqueio" }));
  fireEvent.change(dialog.getByLabelText("Início"), {
    target: { value: "2030-10-27T01:30" },
  });
  expect(dialog.getByRole("option", { name: "UTC+00:00" })).toBeVisible();
});

test("cria um bloqueio de vários dias e mantém a chave da operação ao tentar novamente", async () => {
  document.cookie = "__Secure-barbershop_csrf=fixture-csrf; Secure; Path=/";
  let finish!: (response: Response) => void;
  let finishRefresh!: (response: Response) => void;
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page())
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    )
    .mockResolvedValueOnce(Response.json(block, { status: 201 }))
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishRefresh = resolve;
        }),
    );
  render(<ScheduleBlocks professionalId={professionalId} />);
  const trigger = await screen.findByRole("button", { name: "Novo bloqueio" });
  fireEvent.click(trigger);
  const dialog = screen.getByRole("dialog", { name: "Novo bloqueio" });
  const form = within(dialog);
  fireEvent.change(form.getByLabelText("Início"), {
    target: { value: "2030-04-03T10:00" },
  });
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-05T16:00" },
  });
  fireEvent.change(form.getByLabelText("Motivo"), {
    target: { value: "  Folga fictícia " },
  });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  fireEvent.submit(form.getByRole("form"));
  expect(fetch).toHaveBeenCalledTimes(2);
  expect(form.getByRole("button", { name: "Cancelar" })).toBeDisabled();
  await act(async () => finish(new Response(null, { status: 503 })));
  expect(form.getByText("Não foi possível criar o bloqueio")).toBeVisible();
  expect(form.getByLabelText("Início")).toHaveValue("2030-04-03T10:00");
  expect(form.getByLabelText("Motivo")).toHaveValue("  Folga fictícia ");
  expect(fetch).toHaveBeenCalledTimes(2);
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  expect(await screen.findByText("Bloqueio criado")).toBeVisible();
  expect(await screen.findByText("Folga fictícia")).toBeVisible();
  await act(async () => finishRefresh(new Response(null, { status: 503 })));
  expect(screen.getByText("Não foi possível atualizar a lista")).toBeVisible();
  expect(screen.getByText("Folga fictícia")).toBeVisible();
  const writes = fetch.mock.calls.filter(([, init]) => init?.method === "POST");
  expect(writes).toHaveLength(2);
  const first = writes[0][1];
  expect(new Headers(first?.headers).get("X-CSRF-Token")).toBe("fixture-csrf");
  expect(JSON.parse(String(first?.body))).toEqual({
    operation_key: expect.any(String),
    time_zone: "America/Sao_Paulo",
    reason: "Folga fictícia",
    starts_at: "2030-04-03T10:00:00-03:00",
    ends_at: "2030-04-05T16:00:00-03:00",
  });
  expect(writes[1][1]?.body).toBe(first?.body);
  await waitFor(() => expect(trigger).toHaveFocus());
});

test("bloqueia o formulário e notifica a tela após read_only", async () => {
  const onReadOnly = vi.fn();
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page())
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "read_only",
          message: "Mensagem remota",
          request_id: "test",
        },
        { status: 403 },
      ),
    );
  render(
    <ScheduleBlocks professionalId={professionalId} onReadOnly={onReadOnly} />,
  );
  fireEvent.click(await screen.findByRole("button", { name: "Novo bloqueio" }));
  const dialog = within(screen.getByRole("dialog", { name: "Novo bloqueio" }));
  fireEvent.change(dialog.getByLabelText("Início"), {
    target: { value: "2030-04-03T10:00" },
  });
  fireEvent.change(dialog.getByLabelText("Fim"), {
    target: { value: "2030-04-05T16:00" },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(onReadOnly).toHaveBeenCalledOnce());
  expect(dialog.getByRole("button", { name: "Salvar" })).toBeDisabled();
  expect(dialog.queryByText("Mensagem remota")).not.toBeInTheDocument();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(screen.getByText("Modo somente leitura")).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "Novo bloqueio" }),
  ).not.toBeInTheDocument();
});
