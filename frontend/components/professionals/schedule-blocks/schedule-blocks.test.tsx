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
  vi.useRealTimers();
  vi.restoreAllMocks();
  document.cookie = "__Secure-barbershop_csrf=; Max-Age=0; Path=/";
});

function impactResponse(count: number, reference = "referencia-ficticia") {
  return Response.json(
    {
      code: "appointment_impact",
      request_id: "test",
      message: "Confira o impacto",
      affected_count: count,
      impact_reference: reference,
    },
    { status: 409 },
  );
}

async function fillBlockForImpact() {
  fireEvent.click(await screen.findByRole("button", { name: "Novo bloqueio" }));
  const form = within(screen.getByRole("dialog", { name: "Novo bloqueio" }));
  fireEvent.change(form.getByLabelText("Início"), {
    target: { value: "2030-04-03T10:00" },
  });
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-05T16:00" },
  });
  fireEvent.change(form.getByLabelText("Motivo"), {
    target: { value: "Rascunho fictício" },
  });
  return form;
}

test("permite manter as reservas afetadas e confirma o bloqueio pela mesma chave", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page())
    .mockResolvedValueOnce(impactResponse(2))
    .mockImplementationOnce(async (_path, init) => {
      const { operation_key } = JSON.parse(String(init?.body));
      return Response.json({ ...block, operation_key }, { status: 201 });
    })
    .mockResolvedValueOnce(page([block]));
  render(<ScheduleBlocks professionalId={professionalId} />);
  const form = await fillBlockForImpact();
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  const impact = within(
    await screen.findByRole("dialog", { name: "Agendamentos afetados" }),
  );
  expect(impact.getByText(/2 agendamentos/)).toBeVisible();
  fireEvent.click(impact.getByRole("button", { name: "Manter todas" }));
  expect(await screen.findByText("Bloqueio criado")).toBeVisible();
  const initial = JSON.parse(String(fetch.mock.calls[1][1]?.body));
  const confirmed = JSON.parse(String(fetch.mock.calls[2][1]?.body));
  expect(confirmed).toEqual({
    ...initial,
    impact_confirmation: {
      reference: "referencia-ficticia",
      decision: "keep_all",
    },
  });
});

test("exige justificativa, mostra o novo impacto e permite repetir uma edição após falha", async () => {
  const edited = { ...block, ends_at: "2030-04-05T20:00:00Z" };
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(impactResponse(1, "primeira-referencia"))
    .mockResolvedValueOnce(impactResponse(3, "referencia-atualizada"))
    .mockResolvedValueOnce(new Response(null, { status: 503 }))
    .mockResolvedValueOnce(Response.json(edited));
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio/ }),
  );
  const form = within(screen.getByRole("dialog", { name: "Editar bloqueio" }));
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-05T17:00" },
  });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  const dialog = within(
    await screen.findByRole("dialog", { name: "Agendamentos afetados" }),
  );
  expect(dialog.getByText(/1 agendamento/)).toBeVisible();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar todas" }));
  expect(dialog.getByRole("button", { name: "Cancelar todas" })).toBeDisabled();
  expect(dialog.getByLabelText("Justificativa")).toHaveFocus();
  fireEvent.change(dialog.getByLabelText("Justificativa"), {
    target: { value: "  Ajuste fictício  " },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar todas" }));
  expect(await dialog.findByText(/3 agendamentos/)).toBeVisible();
  expect(dialog.getByRole("button", { name: "Manter todas" })).toBeVisible();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar todas" }));
  expect(dialog.getByLabelText("Justificativa")).toHaveValue(
    "  Ajuste fictício  ",
  );
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar todas" }));
  expect(
    await dialog.findByText("Não foi possível editar o bloqueio"),
  ).toBeVisible();
  expect(dialog.getByLabelText("Justificativa")).toHaveValue(
    "  Ajuste fictício  ",
  );
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar todas" }));
  expect(await screen.findByText("Bloqueio atualizado")).toBeVisible();
  expect(JSON.parse(String(fetch.mock.calls[4][1]?.body))).toEqual({
    ends_at: "2030-04-05T17:00:00-03:00",
    impact_confirmation: {
      reference: "referencia-atualizada",
      decision: "cancel_all",
      justification: "Ajuste fictício",
    },
  });
  expect(fetch.mock.calls[3][1]?.body).toBe(fetch.mock.calls[4][1]?.body);
});

test("volta do impacto ao rascunho com foco no botão Salvar e sem gravar", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page())
    .mockResolvedValueOnce(impactResponse(2));
  render(<ScheduleBlocks professionalId={professionalId} />);
  const form = await fillBlockForImpact();
  const save = form.getByRole("button", { name: "Salvar" });
  save.focus();
  fireEvent.click(save);
  const impact = within(
    await screen.findByRole("dialog", { name: "Agendamentos afetados" }),
  );
  fireEvent.click(impact.getByRole("button", { name: "Voltar" }));
  expect(
    screen.queryByRole("dialog", { name: "Agendamentos afetados" }),
  ).not.toBeInTheDocument();
  expect(form.getByLabelText("Motivo")).toHaveValue("Rascunho fictício");
  expect(save).toHaveFocus();
  expect(fetch).toHaveBeenCalledTimes(2);
});

test("uma confirmação repetida reconcilia o estado mais recente do bloqueio", async () => {
  const latest = {
    ...block,
    ends_at: "2030-04-05T21:00:00Z",
    reason: "Alteração em outra sessão",
  };
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(impactResponse(2))
    .mockRejectedValueOnce(new Error("resposta perdida"))
    .mockResolvedValueOnce(Response.json(latest));
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio/ }),
  );
  const form = within(screen.getByRole("dialog", { name: "Editar bloqueio" }));
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-05T17:00" },
  });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  const impact = within(
    await screen.findByRole("dialog", { name: "Agendamentos afetados" }),
  );
  fireEvent.click(impact.getByRole("button", { name: "Manter todas" }));
  expect(
    await impact.findByText("Não foi possível editar o bloqueio"),
  ).toBeVisible();
  fireEvent.click(impact.getByRole("button", { name: "Manter todas" }));
  expect(await screen.findByText("Bloqueio atualizado")).toBeVisible();
  expect(screen.getByText(latest.reason)).toBeVisible();
  expect(fetch.mock.calls[2][1]?.body).toBe(fetch.mock.calls[3][1]?.body);
});

test("usa o bloqueio atual do conflito e preserva somente os campos editados", async () => {
  const latest = {
    ...block,
    starts_at: "2030-04-03T14:00:00Z",
    ends_at: "2030-04-05T21:00:00Z",
    reason: "Alteração em outra sessão",
  };
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(impactResponse(1))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "block_changed",
          request_id: "test",
          message: "Bloqueio mudou",
          current_block: latest,
        },
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(
      Response.json({ ...latest, ends_at: "2030-04-05T20:00:00Z" }),
    );
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio/ }),
  );
  const form = within(screen.getByRole("dialog", { name: "Editar bloqueio" }));
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-05T17:00" },
  });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  const impact = within(
    await screen.findByRole("dialog", { name: "Agendamentos afetados" }),
  );
  fireEvent.click(impact.getByRole("button", { name: "Manter todas" }));

  expect(await form.findByText(/Confira os dados atuais/)).toBeVisible();
  expect(form.getByText(/05\/04\/2030.*18:00/)).toBeVisible();
  expect(form.getByLabelText("Início")).toHaveValue("2030-04-03T11:00");
  expect(form.getByLabelText("Fim")).toHaveValue("2030-04-05T17:00");
  expect(form.getByLabelText("Motivo")).toHaveValue(latest.reason);
  expect(fetch).toHaveBeenCalledTimes(3);

  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  expect(await screen.findByText("Bloqueio atualizado")).toBeVisible();
  expect(JSON.parse(String(fetch.mock.calls[3][1]?.body))).toEqual({
    ends_at: "2030-04-05T17:00:00-03:00",
  });
});

test("mantém o editor somente para consulta ao voltar de um impacto recusado", async () => {
  vi.spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(impactResponse(2))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "block_read_only",
          message: "Somente leitura",
          request_id: "test",
        },
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(page());
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio/ }),
  );
  const form = within(screen.getByRole("dialog", { name: "Editar bloqueio" }));
  fireEvent.change(form.getByLabelText("Motivo"), {
    target: { value: "Rascunho de edição" },
  });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  const impact = within(
    await screen.findByRole("dialog", { name: "Agendamentos afetados" }),
  );
  fireEvent.click(impact.getByRole("button", { name: "Manter todas" }));
  expect(await impact.findByText(/somente para consulta/)).toBeVisible();
  fireEvent.click(impact.getByRole("button", { name: "Voltar" }));
  expect(form.getByText(/somente para consulta/)).toBeVisible();
  expect(form.getByLabelText("Motivo")).toHaveValue("Rascunho de edição");
  expect(form.getByRole("button", { name: "Salvar" })).toBeDisabled();
});

test("preserva o início quando o bloqueio começa com o editor aberto", async () => {
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(page([block]));
  render(<ScheduleBlocks professionalId={professionalId} />);
  const edit = await screen.findByRole("button", { name: /Editar bloqueio/ });
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2030-04-03T12:59:59Z"));
  fireEvent.click(edit);
  const dialog = within(
    screen.getByRole("dialog", { name: "Editar bloqueio" }),
  );
  const start = dialog.getByLabelText("Início");
  expect(start).not.toHaveAttribute("readonly");
  fireEvent.change(start, { target: { value: "2030-04-03T11:00" } });
  fireEvent.change(dialog.getByLabelText("Motivo"), {
    target: { value: "Rascunho" },
  });
  await act(() => vi.advanceTimersByTimeAsync(1000));
  expect(start).toHaveAttribute("readonly");
  expect(start).toHaveValue("2030-04-03T10:00");
  expect(dialog.getByLabelText("Motivo")).toHaveValue("Rascunho");
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  fireEvent.click(edit);
  expect(screen.getByLabelText("Início")).toHaveAttribute("readonly");
});

test("reconcilia o início confirmado pelo servidor e preserva fim e motivo do rascunho", async () => {
  const currentStart = "2030-04-03T12:00:00Z";
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "block_started",
          message: "Remota",
          request_id: "test",
          current_start: currentStart,
          current_end: "2030-04-05T21:00:00Z",
        },
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(
      Response.json({
        ...block,
        status: "ongoing",
        starts_at: currentStart,
        ends_at: "2030-04-05T20:00:00Z",
        reason: "Rascunho de motivo",
      }),
    );
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Editar bloqueio" }),
  );
  fireEvent.change(dialog.getByLabelText("Início"), {
    target: { value: "2030-04-03T11:00" },
  });
  fireEvent.change(dialog.getByLabelText("Fim"), {
    target: { value: "2030-04-05T17:00" },
  });
  fireEvent.change(dialog.getByLabelText("Motivo"), {
    target: { value: "Rascunho de motivo" },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByText(/o início foi preservado/)).toBeVisible();
  expect(dialog.getByLabelText("Início")).toHaveAttribute("readonly");
  expect(dialog.getByLabelText("Início")).toHaveValue("2030-04-03T09:00");
  expect(dialog.getByLabelText("Fim")).toHaveValue("2030-04-05T17:00");
  expect(dialog.getByLabelText("Motivo")).toHaveValue("Rascunho de motivo");
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await screen.findByText("Bloqueio atualizado")).toBeVisible();
  expect(JSON.parse(String(fetch.mock.calls[2][1]?.body))).toEqual({
    ends_at: "2030-04-05T17:00:00-03:00",
    reason: "Rascunho de motivo",
  });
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

test("repete a criação de vários dias com a mesma chave e aplica o estado atual do bloqueio", async () => {
  document.cookie = "__Secure-barbershop_csrf=fixture-csrf; Secure; Path=/";
  const current = { ...block, reason: "Motivo atualizado em outra sessão" };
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
    .mockImplementationOnce(async (_path, request) => {
      const { operation_key } = JSON.parse(String(request?.body));
      return Response.json({ ...current, operation_key }, { status: 201 });
    })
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
  expect(await screen.findByText(current.reason)).toBeVisible();
  await act(async () => finishRefresh(new Response(null, { status: 503 })));
  expect(screen.getByText("Não foi possível atualizar a lista")).toBeVisible();
  expect(screen.getByText(current.reason)).toBeVisible();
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

test("mantém o formulário aberto se a resposta confirmar outra chave", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page())
    .mockResolvedValueOnce(
      Response.json(
        { ...block, reason: undefined, operation_key: professionalId },
        { status: 201 },
      ),
    );
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(await screen.findByRole("button", { name: "Novo bloqueio" }));
  const form = within(screen.getByRole("dialog", { name: "Novo bloqueio" }));
  fireEvent.change(form.getByLabelText("Início"), {
    target: { value: "2030-04-03T10:00" },
  });
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-05T16:00" },
  });
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
  expect(
    await form.findByText("Não foi possível criar o bloqueio"),
  ).toBeVisible();
  expect(form.getByLabelText("Início")).toHaveValue("2030-04-03T10:00");
  expect(fetch).toHaveBeenCalledTimes(2);
});

test("mostra a recusa de início no passado no campo e permite corrigir o horário", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page())
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "validation_failed",
          message: "Mensagem remota",
          request_id: "test",
          fields: [
            {
              field: "starts_at",
              code: "start_in_past",
              message: "Texto remoto",
            },
          ],
        },
        { status: 400 },
      ),
    )
    .mockImplementationOnce(async (_path, request) => {
      const { operation_key } = JSON.parse(String(request?.body));
      return Response.json(
        { ...block, starts_at: "2030-04-03T13:01:00Z", operation_key },
        { status: 201 },
      );
    })
    .mockImplementation(async () => page());
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(await screen.findByRole("button", { name: "Novo bloqueio" }));
  const form = within(screen.getByRole("dialog", { name: "Novo bloqueio" }));
  const start = form.getByLabelText("Início");
  const save = form.getByRole("button", { name: "Salvar" });
  fireEvent.change(start, { target: { value: "2030-04-03T10:00" } });
  fireEvent.change(form.getByLabelText("Fim"), {
    target: { value: "2030-04-05T16:00" },
  });
  fireEvent.change(form.getByLabelText("Motivo"), {
    target: { value: block.reason },
  });
  fireEvent.click(save);
  expect(
    await form.findByText(
      "O horário de início já passou. Escolha um horário futuro.",
    ),
  ).toBeVisible();
  expect(start).toHaveAttribute("aria-invalid", "true");
  expect(form.queryByText("Texto remoto")).not.toBeInTheDocument();
  fireEvent.click(save);
  expect(fetch).toHaveBeenCalledTimes(2);
  fireEvent.change(start, { target: { value: "2030-04-03T10:01" } });
  expect(start).not.toHaveAttribute("aria-invalid");
  expect(form.getByLabelText("Motivo")).toHaveValue(block.reason);
  fireEvent.click(save);
  expect(await screen.findByText("Bloqueio criado")).toBeVisible();
});

test("distingue os horários quando o relógio volta na confirmação de cancelamento", async () => {
  const interval = {
    ...block,
    starts_at: "2030-10-27T00:30:00Z",
    ends_at: "2030-10-27T01:15:00Z",
  };
  vi.spyOn(globalThis, "fetch").mockImplementationOnce(async () =>
    Response.json({
      ...(await page([interval]).json()),
      time_zone: "Europe/London",
    }),
  );
  render(<ScheduleBlocks professionalId={professionalId} />);
  const action = await screen.findByRole("button", {
    name: /Cancelar bloqueio de .*01:30 GMT\+01:00.*01:15 GMT/,
  });
  fireEvent.click(action);
  // Intl can render the zero offset as either GMT or GMT+00:00.
  expect(
    screen.getByRole("dialog", { name: "Cancelar bloqueio" }),
  ).toHaveAccessibleDescription(
    /^27\/10\/2030, 01:30 GMT\+01:00 – 27\/10\/2030, 01:15 GMT(?:\+00:00)?$/,
  );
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

test("edita horário futuro e limpa o motivo enviando somente os campos alterados", async () => {
  const changed = {
    ...block,
    starts_at: "2030-04-03T14:00:00Z",
    ends_at: "2030-04-05T20:00:00Z",
    reason: undefined,
  };
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(Response.json(changed));
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Editar bloqueio" }),
  );
  expect(dialog.getByLabelText("Início")).toHaveValue("2030-04-03T10:00");
  expect(dialog.getByLabelText("Fim")).toHaveValue("2030-04-05T16:00");
  expect(dialog.getByLabelText("Motivo")).toHaveValue("Folga fictícia");
  expect(dialog.getByRole("button", { name: "Salvar" })).toBeDisabled();
  fireEvent.change(dialog.getByLabelText("Início"), {
    target: { value: "2030-04-03T11:00" },
  });
  fireEvent.change(dialog.getByLabelText("Motivo"), { target: { value: "" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await screen.findByText("Bloqueio atualizado")).toBeVisible();
  expect(screen.getByText(/11:00.*17:00/)).toBeVisible();
  expect(screen.queryByText("Folga fictícia")).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(2);
  expect(fetch.mock.calls[1][0]).toBe(
    `/api/v1/professionals/${professionalId}/schedule-blocks/${block.id}`,
  );
  expect(fetch.mock.calls[1][1]?.method).toBe("PATCH");
  expect(JSON.parse(String(fetch.mock.calls[1][1]?.body))).toEqual({
    starts_at: "2030-04-03T11:00:00-03:00",
    reason: null,
  });
});

test("preserva início em andamento e mantém o rascunho depois de uma falha", async () => {
  const ongoing = { ...block, status: "ongoing" } satisfies ScheduleBlock;
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([ongoing]))
    .mockResolvedValueOnce(new Response(null, { status: 500 }))
    .mockResolvedValueOnce(
      Response.json({
        ...ongoing,
        ends_at: "2030-04-05T20:00:00Z",
        reason: "Rascunho de motivo",
      }),
    );
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Editar bloqueio" }),
  );
  expect(dialog.getByLabelText("Início")).toHaveAttribute("readonly");
  fireEvent.change(dialog.getByLabelText("Fim"), {
    target: { value: "2030-04-05T17:00" },
  });
  fireEvent.change(dialog.getByLabelText("Motivo"), {
    target: { value: "Rascunho de motivo" },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(
    await dialog.findByText("Não foi possível editar o bloqueio"),
  ).toBeVisible();
  expect(dialog.getByLabelText("Fim")).toHaveValue("2030-04-05T17:00");
  expect(dialog.getByLabelText("Motivo")).toHaveValue("Rascunho de motivo");
  expect(screen.getByText("Folga fictícia")).toBeVisible();
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await screen.findByText("Bloqueio atualizado")).toBeVisible();
  expect(screen.getByText("Rascunho de motivo")).toBeVisible();
  expect(JSON.parse(String(fetch.mock.calls[2][1]?.body))).toEqual({
    ends_at: "2030-04-05T17:00:00-03:00",
    reason: "Rascunho de motivo",
  });
});

test("fechar a confirmação de cancelamento devolve o foco e não grava", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]));
  render(<ScheduleBlocks professionalId={professionalId} />);
  const trigger = await screen.findByRole("button", {
    name: /Cancelar bloqueio de/,
  });
  fireEvent.click(trigger);
  const dialog = within(
    screen.getByRole("dialog", { name: "Cancelar bloqueio" }),
  );
  expect(dialog.getByText(/10:00.*16:00/)).toBeVisible();
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(fetch).toHaveBeenCalledOnce();
  await waitFor(() => expect(trigger).toHaveFocus());
});

test("falha preserva o bloqueio e nova confirmação o move para o histórico", async () => {
  document.cookie = "__Secure-barbershop_csrf=fixture-csrf; Secure; Path=/";
  const cancelled = { ...block, status: "cancelled" } satisfies ScheduleBlock;
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(new Response(null, { status: 503 }))
    .mockResolvedValueOnce(Response.json(cancelled))
    .mockResolvedValueOnce(page())
    .mockResolvedValueOnce(page([cancelled]));
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Cancelar bloqueio de/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Cancelar bloqueio" }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(
    await dialog.findByText("Não foi possível cancelar o bloqueio"),
  ).toBeVisible();
  const list = screen.getByRole("region", { name: "Lista de bloqueios" });
  expect(within(list).getByText("Folga fictícia")).toBeVisible();
  expect(dialog.getByRole("button", { name: "Confirmar" })).toBeEnabled();
  expect(dialog.getByRole("button", { name: "Cancelar" })).toBeEnabled();
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(await screen.findByText("Bloqueio cancelado")).toBeVisible();
  expect(within(list).queryByText("Folga fictícia")).not.toBeInTheDocument();
  await waitFor(() => expect(list).toHaveFocus());
  const writes = fetch.mock.calls.filter(([, init]) => init?.method === "POST");
  expect(writes).toHaveLength(2);
  expect(writes[1][0]).toBe(
    `/api/v1/professionals/${professionalId}/schedule-blocks/${block.id}/cancellation`,
  );
  expect(writes[1][1]?.body).toBeUndefined();
  expect(new Headers(writes[1][1]?.headers).get("X-CSRF-Token")).toBe(
    "fixture-csrf",
  );
  fireEvent.change(screen.getByLabelText("Mostrar"), {
    target: { value: "history" },
  });
  expect(await screen.findByText("Folga fictícia")).toBeVisible();
  expect(screen.getByText("Cancelado", { exact: true })).toBeVisible();
  expect(
    screen.queryByRole("button", {
      name: /Cancelar bloqueio de|Editar bloqueio|Novo bloqueio/,
    }),
  ).not.toBeInTheDocument();
});

test("reconcilia a lista quando o bloqueio termina antes da confirmação", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(
      Response.json(
        { code: "block_read_only", message: "Remota", request_id: "test" },
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(page())
    .mockResolvedValueOnce(page([{ ...block, status: "ended" }]));
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Cancelar bloqueio de/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Cancelar bloqueio" }),
  );
  const confirm = dialog.getByRole("button", { name: "Confirmar" });
  fireEvent.click(confirm);
  expect(await dialog.findByText(/somente para consulta/)).toBeVisible();
  expect(confirm).toBeDisabled();
  fireEvent.click(confirm);
  expect(fetch).toHaveBeenCalledTimes(3);
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(screen.getByText("Nenhum bloqueio vigente ou futuro.")).toBeVisible();
  await waitFor(() =>
    expect(
      screen.getByRole("region", { name: "Lista de bloqueios" }),
    ).toHaveFocus(),
  );
  fireEvent.change(screen.getByLabelText("Mostrar"), {
    target: { value: "history" },
  });
  expect(await screen.findByText("Encerrado")).toBeVisible();
  expect(
    fetch.mock.calls.filter(([, init]) => init?.method === "POST"),
  ).toHaveLength(1);
});

test("bloqueia nova edição mesmo se a atualização após a recusa falhar", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(page([block]))
    .mockResolvedValueOnce(
      Response.json(
        { code: "block_read_only", message: "Remota", request_id: "test" },
        { status: 409 },
      ),
    )
    .mockResolvedValueOnce(new Response(null, { status: 503 }));
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /Editar bloqueio de/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Editar bloqueio" }),
  );
  fireEvent.change(dialog.getByLabelText("Motivo"), {
    target: { value: "Rascunho de motivo" },
  });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByText(/somente para consulta/)).toBeVisible();
  expect(dialog.getByLabelText("Motivo")).toHaveValue("Rascunho de motivo");
  expect(dialog.getByRole("button", { name: "Salvar" })).toBeDisabled();
  fireEvent.submit(dialog.getByRole("form"));
  fireEvent.click(dialog.getByRole("button", { name: "Cancelar" }));
  expect(
    await screen.findByText("Não foi possível atualizar a lista"),
  ).toBeVisible();
  expect(
    screen.queryByRole("button", {
      name: /Editar bloqueio de|Cancelar bloqueio de/,
    }),
  ).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Novo bloqueio" })).toBeEnabled();
  expect(fetch).toHaveBeenCalledTimes(3);
});

test("não oferece cancelamento em modo somente leitura", async () => {
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(page([block], false));
  render(<ScheduleBlocks professionalId={professionalId} />);
  expect(await screen.findByText("Folga fictícia")).toBeVisible();
  expect(screen.getByText("Modo somente leitura")).toBeVisible();
  expect(
    screen.queryByRole("button", { name: /Cancelar bloqueio de/ }),
  ).not.toBeInTheDocument();
});

test("volta à página anterior ao cancelar o último bloqueio da página", async () => {
  const firstPageBlock = {
    ...block,
    id: "6fd4d68a-7385-4e71-8cf7-38e901c3df69",
    reason: "Bloqueio da primeira página",
  };
  const responseAt = async (
    items: ScheduleBlock[],
    offset: number,
    hasMore = false,
  ) =>
    Response.json({
      ...(await page(items).json()),
      offset,
      has_more: hasMore,
      next_cursor: hasMore ? "cursor-da-primeira-pagina" : undefined,
    });
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockImplementationOnce(() => responseAt([firstPageBlock], 0, true))
    .mockImplementationOnce(() => responseAt([block], 20))
    .mockResolvedValueOnce(Response.json({ ...block, status: "cancelled" }))
    .mockImplementationOnce(() => responseAt([], 20))
    .mockImplementationOnce(() => responseAt([firstPageBlock], 0));
  render(<ScheduleBlocks professionalId={professionalId} />);
  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  fireEvent.click(
    await screen.findByRole("button", { name: /Cancelar bloqueio/ }),
  );
  const dialog = within(
    screen.getByRole("dialog", { name: "Cancelar bloqueio" }),
  );
  fireEvent.click(dialog.getByRole("button", { name: "Confirmar" }));
  expect(await screen.findByText("Bloqueio da primeira página")).toBeVisible();
  expect(screen.getByText("Bloqueio cancelado")).toBeVisible();
  expect(screen.getByText("Página 1")).toBeVisible();
  expect(screen.getByRole("button", { name: "Próxima" })).toBeDisabled();
  expect(
    [1, 3, 4].map((index) => {
      const [path] = fetch.mock.calls[index];
      const query = new URL(String(path), location.origin).searchParams;
      return [query.get("offset"), query.get("cursor")];
    }),
  ).toEqual([
    ["20", "cursor-da-primeira-pagina"],
    ["20", "cursor-da-primeira-pagina"],
    ["0", null],
  ]);
});
