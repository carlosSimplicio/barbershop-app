import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { PublicAppointmentLookup } from "./public-appointment-lookup";

const slug = "barbearia";
const phone = "1100000001";
const formattedPhone = "(11) 0000-0001";
const timeZone = "America/New_York";

function appointment(id: number, service: string, startsAt: string) {
  return {
    id: `00000000-0000-4000-8000-${String(id).padStart(12, "0")}`,
    service_name: service,
    professional_name: "Ana",
    starts_at: startsAt,
  };
}

function page(appointments: ReturnType<typeof appointment>[], cursor?: string) {
  return Response.json({
    time_zone: timeZone,
    appointments,
    next_cursor: cursor,
  });
}

function changePhone(value = phone) {
  fireEvent.change(screen.getByLabelText("Telefone com DDD"), {
    target: { value },
  });
}

function submit() {
  fireEvent.submit(screen.getByRole("form", { name: "Meus agendamentos" }));
}

function deferredResponse() {
  let resolve!: (value: Response) => void;
  const promise = new Promise<Response>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

afterEach(() => vi.unstubAllGlobals());

test("busca apenas após envio explícito e distingue horários locais repetidos", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValue(
      page([
        appointment(1, "Corte", "2027-11-07T05:30:00Z"),
        appointment(2, "Barba", "2027-11-07T06:30:00Z"),
      ]),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);

  changePhone();
  expect(fetch).not.toHaveBeenCalled();
  submit();

  expect(await screen.findByText("Corte")).toBeVisible();
  expect(
    screen.getByRole("region", { name: "Resultados da consulta" }),
  ).toHaveFocus();
  expect(screen.getByText(/01:30.*GMT-04:00/)).toBeVisible();
  expect(screen.getByText(/01:30.*GMT-05:00/)).toBeVisible();
  expect(screen.getAllByText("com Ana")).toHaveLength(2);
  const [path, options] = fetch.mock.calls[0];
  expect(path).toBe(
    "/api/v1/public/establishments/barbearia/appointments/lookup",
  );
  expect(options).toMatchObject({
    credentials: "omit",
    method: "POST",
    redirect: "error",
    cache: "no-store",
  });
  expect(JSON.parse(options.body)).toEqual({ phone: formattedPhone });
});

test("envia o cursor no corpo e revisita páginas carregadas sem nova consulta", async () => {
  const first = appointment(1, "Corte", "2027-11-07T05:30:00Z");
  const second = appointment(2, "Barba", "2027-11-07T06:30:00Z");
  const last = appointment(3, "Lavagem", "2027-11-07T07:30:00Z");
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(page([first], "segunda-pagina"))
    .mockResolvedValueOnce(page([second], "terceira-pagina"))
    .mockResolvedValueOnce(page([last]));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  expect(await screen.findByText("Barba")).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[1][1].body)).toEqual({
    phone: formattedPhone,
    cursor: "segunda-pagina",
  });
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  expect(await screen.findByText("Lavagem")).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual({
    phone: formattedPhone,
    cursor: "terceira-pagina",
  });
  expect(screen.getByRole("button", { name: "Próxima" })).toBeDisabled();

  fireEvent.click(screen.getByRole("button", { name: "Anterior" }));
  expect(screen.getByText("Barba")).toBeVisible();
  expect(screen.getByText("Página 2")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Anterior" }));
  expect(screen.getByText("Corte")).toBeVisible();
  expect(screen.getByRole("button", { name: "Anterior" })).toBeDisabled();
  expect(
    screen.getByRole("region", { name: "Resultados da consulta" }),
  ).toHaveFocus();
  fireEvent.click(screen.getByRole("button", { name: "Próxima" }));
  expect(screen.getByText("Barba")).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(3);
});

test("repete a página que falhou mesmo depois de voltar a uma página carregada", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      page([appointment(1, "Corte", "2027-11-07T05:30:00Z")], "segunda-pagina"),
    )
    .mockRejectedValueOnce(new Error("Falha fictícia"))
    .mockResolvedValueOnce(
      page([appointment(2, "Barba", "2027-11-07T06:30:00Z")]),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  fireEvent.click(await screen.findByRole("button", { name: "Próxima" }));
  fireEvent.click(
    await screen.findByRole("button", { name: "Tentar novamente" }),
  );
  expect(await screen.findByText("Barba")).toBeVisible();
  expect(screen.getByText("Página 2")).toBeVisible();
  expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual({
    phone: formattedPhone,
    cursor: "segunda-pagina",
  });
});

test("anuncia o carregamento e a lista vazia", async () => {
  const response = deferredResponse();
  const fetch = vi.fn().mockReturnValue(response.promise);
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  expect(screen.getByRole("status")).toHaveTextContent(
    "Consultando agendamentos",
  );
  submit();
  expect(fetch).toHaveBeenCalledTimes(1);
  await act(async () => response.resolve(page([])));
  expect(screen.getByRole("status")).toHaveTextContent(
    "Nenhum próximo agendamento encontrado.",
  );
});

test("cancela a busca de outro telefone e ignora sua resposta atrasada", async () => {
  const delayed = deferredResponse();
  const fetch = vi
    .fn()
    .mockReturnValueOnce(delayed.promise)
    .mockResolvedValueOnce(
      page([appointment(2, "Barba", "2027-11-07T06:30:00Z")]),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  const previousSignal: AbortSignal = fetch.mock.calls[0][1].signal;
  changePhone("1100000002");
  expect(previousSignal.aborted).toBe(true);
  expect(fetch).toHaveBeenCalledTimes(1);
  submit();
  expect(await screen.findByText("Barba")).toBeVisible();

  await act(async () =>
    delayed.resolve(page([appointment(1, "Corte", "2027-11-07T05:30:00Z")])),
  );
  expect(screen.queryByText("Corte")).not.toBeInTheDocument();
  changePhone();
  expect(screen.queryByText("Barba")).not.toBeInTheDocument();
});

test("descarta telefone e requisição ao trocar de perfil ou sair da página", async () => {
  const delayed = deferredResponse();
  const fetch = vi.fn().mockReturnValue(delayed.promise);
  vi.stubGlobal("fetch", fetch);
  const { rerender, unmount } = render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  rerender(<PublicAppointmentLookup slug="outro-perfil" />);
  expect(fetch.mock.calls[0][1].signal.aborted).toBe(true);
  expect(screen.getByLabelText("Telefone com DDD")).toHaveValue("");
  changePhone();
  submit();
  expect(fetch.mock.calls[1][0]).toContain("/outro-perfil/");
  unmount();
  expect(fetch.mock.calls[1][1].signal.aborted).toBe(true);
});

test("apresenta o limite e oferece nova tentativa após falha temporária", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json(
        {
          code: "rate_limited",
          message: "Mensagem da API",
          request_id: "test",
        },
        { status: 429 },
      ),
    )
    .mockRejectedValueOnce(new Error("Falha fictícia"))
    .mockResolvedValueOnce(page([]));
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  expect(await screen.findByText("Limite de consultas atingido")).toBeVisible();
  expect(screen.queryByText("Mensagem da API")).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));

  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Não foi possível consultar os agendamentos",
  );
  expect(fetch).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  expect(
    await screen.findByText("Nenhum próximo agendamento encontrado."),
  ).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(3);
});

test("limpa os dados antes de preservar a página no histórico do navegador", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValue(
      page([appointment(1, "Corte", "2027-11-07T05:30:00Z")], "segunda-pagina"),
    );
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();
  expect(await screen.findByText("Corte")).toBeVisible();

  fireEvent(window, new Event("pagehide"));
  expect(screen.queryByText("Corte")).not.toBeInTheDocument();
  expect(screen.getByLabelText("Telefone com DDD")).toHaveValue("");
  expect(
    screen.queryByRole("button", { name: "Próxima" }),
  ).not.toBeInTheDocument();
});

test("leva o foco ao campo quando falta um telefone completo", () => {
  const fetch = vi.fn();
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  submit();
  expect(screen.getByLabelText("Telefone com DDD")).toHaveFocus();
  expect(screen.getByLabelText("Telefone com DDD")).toHaveAccessibleDescription(
    "Informe um telefone com DDD.",
  );
  expect(fetch).not.toHaveBeenCalled();
});

test("mantém o foco no telefone se a pessoa volta ao campo enquanto aguarda uma página", async () => {
  const pending = deferredResponse();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      page([appointment(1, "Corte", "2027-11-07T05:30:00Z")], "segunda-pagina"),
    )
    .mockReturnValueOnce(pending.promise);
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  const next = await screen.findByRole("button", { name: "Próxima" });
  next.focus();
  fireEvent.click(next);
  const phoneField = screen.getByLabelText("Telefone com DDD");
  phoneField.focus();

  await act(async () =>
    pending.resolve(page([appointment(2, "Barba", "2027-11-07T06:30:00Z")])),
  );
  expect(screen.getByText("Barba")).toBeVisible();
  expect(phoneField).toHaveFocus();
});

test("leva o foco aos resultados quando o botão de nova tentativa some durante a consulta", async () => {
  const pending = deferredResponse();
  const fetch = vi
    .fn()
    .mockRejectedValueOnce(new Error("Falha fictícia"))
    .mockReturnValueOnce(pending.promise);
  vi.stubGlobal("fetch", fetch);
  render(<PublicAppointmentLookup slug={slug} />);
  changePhone();
  submit();

  const retry = await screen.findByRole("button", { name: "Tentar novamente" });
  retry.focus();
  fireEvent.click(retry);
  expect(retry).not.toBeInTheDocument();

  await act(async () =>
    pending.resolve(page([appointment(1, "Corte", "2027-11-07T05:30:00Z")])),
  );
  expect(
    screen.getByRole("region", { name: "Resultados da consulta" }),
  ).toHaveFocus();
});
