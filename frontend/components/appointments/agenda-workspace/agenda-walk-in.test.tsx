import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import { AgendaWorkspace } from "./agenda-workspace";

const router = vi.hoisted(() => ({ replace: vi.fn() }));
const reload = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/components/session/auth-provider/auth-provider", () => ({
  useAuthSession: () => ({ reload }),
}));

const date = "2027-01-04";
const timeZone = "America/Sao_Paulo";
const professionalId = "1eb8ab91-eda6-49e1-9d9e-93f3cefbd354";
const peerId = "f6337390-13be-4cb7-a088-bbb071102954";
const cutId = "4ea7c447-a264-4e75-9f6c-ad897253d719";
const beardId = "1f5bc481-756f-425e-b5af-dfc103de1ba4";
const courtesyId = "ba77e58b-ede5-44e7-8a1c-4ebda3df9ebb";

const professionals = [
  { id: professionalId, name: "Lu" },
  { id: peerId, name: "Bia" },
];
const services = [
  { id: cutId, name: "Corte", price_cents: 4000 },
  { id: beardId, name: "Barba", price_cents: 2500 },
  { id: courtesyId, name: "Cortesia", price_cents: 0 },
].map((service) => ({ ...service, duration_minutes: 30, professionals }));

const walkIn = {
  id: "walk-in",
  professional_id: professionalId,
  professional_name: "Lu",
  service_id: cutId,
  service_name: "Corte",
  occurred_at: `${date}T13:00:00Z`,
  registered_at: `${date}T13:00:30Z`,
  version: "0",
  price_cents: 4000,
  completion: {
    charged_amount_cents: 4000,
    payment_method: "pix",
    commission_amount_cents: 400,
    completed_at: `${date}T13:00:00Z`,
  },
};

function appointment(id: string, client: string, start: string) {
  return {
    id,
    professional_id: professionalId,
    professional_name: "Lu",
    service_id: cutId,
    service_name: "Corte",
    client_name: client,
    starts_at: `${date}T${start}:00Z`,
    ends_at: `${date}T18:00:00Z`,
    state: "canceled",
    version: "0",
    price_cents: 4000,
  };
}

type Body = Record<string, unknown>;
type Reply = (body: Body) => { body: unknown; status: number };

afterEach(() => {
  vi.restoreAllMocks();
});

function renderAgenda({
  owner = true,
  page = {},
  replies = [],
}: { owner?: boolean; page?: object; replies?: Reply[] } = {}) {
  const posts: Body[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
    const path = String(url);
    if (init?.method === "POST") {
      expect(path).toBe("/api/v1/walk-ins");
      const body = JSON.parse(String(init.body)) as Body;
      posts.push(body);
      const reply = replies[posts.length - 1](body);
      return json(reply.body, reply.status);
    }
    if (path.endsWith("/options"))
      return json({ time_zone: timeZone, services });
    if (path.startsWith("/api/v1/appointments?"))
      return json({
        date,
        time_zone: timeZone,
        as_of: `${date}T13:00:30Z`,
        appointments: [],
        walk_ins: [],
        has_more: false,
        limit: 20,
        offset: 0,
        can_write: true,
        ...page,
      });
    return json({ code: "internal_error" }, 503);
  });
  render(
    <AgendaWorkspace
      owner={owner}
      professionalId={owner ? undefined : professionalId}
    />,
  );
  return posts;
}

/** Echoes the request as the API does, charging the current price unless another amount is sent. */
const registered: Reply = (body) => {
  const service = services.find(({ id }) => id === body.service_id);
  const price = Number(body.expected_price_cents);
  const occurredAt = new Date(String(body.occurred_at))
    .toISOString()
    .replace(".000Z", "Z");
  return {
    status: 201,
    body: {
      time_zone: timeZone,
      walk_in: {
        ...walkIn,
        professional_id: body.professional_id,
        service_id: body.service_id,
        service_name: service?.name,
        client_name: (body.client as { name: string } | undefined)?.name,
        occurred_at: occurredAt,
        price_cents: price,
        completion: {
          charged_amount_cents: body.charged_amount_cents ?? price,
          payment_method: body.payment_method,
          commission_amount_cents: 0,
          completed_at: occurredAt,
        },
      },
    },
  };
};

function refused(code: string, status: number, extra: object = {}) {
  return () => ({
    status,
    body: { code, message: "Recusa.", request_id: "test", ...extra },
  });
}

async function openForm() {
  const trigger = screen.getByRole("button", { name: "Registrar atendimento" });
  await waitFor(() => expect(trigger).toBeEnabled());
  fireEvent.click(trigger);
  const modal = within(
    screen.getByRole("dialog", { name: "Registrar atendimento" }),
  );
  await modal.findByRole("option", { name: "Corte" });
  return { modal, submit: modal.getByRole("button", { name: "Registrar" }) };
}

function change(control: HTMLElement, value: string) {
  fireEvent.change(control, { target: { value } });
}

function rowTitles() {
  return within(screen.getByRole("list", { name: "Agenda do dia" }))
    .getAllByRole("listitem")
    .map((row) => row.querySelector("strong")?.textContent);
}

test("intercala reservas e atendimentos por horário e mantém o registro anulado", async () => {
  renderAgenda({
    page: {
      appointments: [
        appointment("a", "Primeira", "12:00"),
        appointment("c", "Última", "15:00"),
      ],
      walk_ins: [
        {
          ...walkIn,
          id: "b",
          completion: { ...walkIn.completion, voided_at: `${date}T14:00:00Z` },
        },
        { ...walkIn, id: "0", client_name: "Encaixe", version: "1" },
      ],
    },
  });
  expect(await screen.findByText("Encaixe")).toBeVisible();
  expect(rowTitles()).toEqual([
    "Primeira",
    "Encaixe",
    "Cliente não identificado",
    "Última",
  ]);
  expect(screen.getAllByText("Sem agendamento")).toHaveLength(2);
  expect(screen.getByText(/^Valor: R\$\s40,00 · Pix$/)).toBeVisible();
  expect(
    screen.getByText(/^Valor desconsiderado: R\$\s40,00 · Pix$/),
  ).toBeVisible();
});

test("profissional registra hoje sem cliente e sem alterar o valor", async () => {
  const posts = renderAgenda({ owner: false, replies: [registered] });
  const { modal, submit } = await openForm();
  expect(modal.queryByLabelText("Profissional")).not.toBeInTheDocument();
  const time = modal.getByLabelText("Horário");
  expect(time).toHaveAttribute("type", "time");
  expect(time).toHaveValue("10:00");
  change(modal.getByLabelText("Serviço"), cutId);
  expect(modal.queryByLabelText("Valor cobrado")).not.toBeInTheDocument();
  expect(modal.getByText(/^Valor: R\$\s40,00$/)).toBeVisible();
  expect(submit).toBeDisabled();
  change(modal.getByLabelText("Forma de pagamento"), "cash");
  change(time, "09:15");
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento registrado")).toBeVisible();
  expect(posts).toEqual([
    {
      operation_key: expect.any(String),
      professional_id: professionalId,
      service_id: cutId,
      occurred_at: `${date}T09:15:00-03:00`,
      time_zone: timeZone,
      expected_price_cents: 4000,
      payment_method: "cash",
    },
  ]);
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(rowTitles()).toEqual(["Cliente não identificado"]);
});

test("proprietário registra outro dia com desconto e cliente, e a lista consultada não muda", async () => {
  const posts = renderAgenda({ replies: [registered] });
  const { modal, submit } = await openForm();
  const time = modal.getByLabelText("Horário");
  expect(time).toHaveValue(`${date}T10:00`);
  change(modal.getByLabelText("Serviço"), cutId);
  change(modal.getByLabelText("Profissional"), peerId);
  change(modal.getByLabelText("Forma de pagamento"), "pix");
  change(modal.getByLabelText("Valor cobrado"), "35");
  change(time, "2027-01-03T18:30");
  expect(submit).toBeEnabled();
  // The client is all or nothing.
  change(modal.getByLabelText("Nome do cliente"), "Cliente fictício");
  expect(submit).toBeDisabled();
  change(modal.getByLabelText("Telefone"), "1100000000");
  fireEvent.click(submit);
  expect(await modal.findByText(/Selecione essa data/)).toBeVisible();
  expect(modal.getByText(/03\/01\/2027 às 18:30/)).toBeVisible();
  expect(posts[0]).toMatchObject({
    professional_id: peerId,
    occurred_at: "2027-01-03T18:30:00-03:00",
    charged_amount_cents: 3500,
    client: { name: "Cliente fictício", phone: "(11) 0000-0000" },
  });
  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  expect(
    screen.getByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeVisible();
});

test("o valor acompanha o serviço até ser editado e dispensa pagamento quando gratuito", async () => {
  const posts = renderAgenda({ replies: [registered] });
  const { modal, submit } = await openForm();
  const service = modal.getByLabelText("Serviço");
  change(service, cutId);
  change(modal.getByLabelText("Profissional"), professionalId);
  change(modal.getByLabelText("Forma de pagamento"), "card");
  expect(modal.getByLabelText("Valor cobrado")).toHaveValue("40,00");
  change(service, beardId);
  expect(modal.getByLabelText("Valor cobrado")).toHaveValue("25,00");
  change(modal.getByLabelText("Valor cobrado"), "30");
  change(service, cutId);
  expect(modal.getByLabelText("Valor cobrado")).toHaveValue("30");
  change(service, courtesyId);
  change(modal.getByLabelText("Valor cobrado"), "0");
  expect(modal.queryByLabelText("Forma de pagamento")).not.toBeInTheDocument();
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento registrado")).toBeVisible();
  expect(posts[0]).not.toHaveProperty("payment_method");
  expect(posts[0]).not.toHaveProperty("charged_amount_cents");
});

test("repete a mesma tentativa após uma falha e pede confirmação do novo preço", async () => {
  const posts = renderAgenda({
    owner: false,
    replies: [
      refused("internal_error", 503),
      refused("price_changed", 409, { current_price_cents: 4500 }),
      registered,
    ],
  });
  const { modal, submit } = await openForm();
  change(modal.getByLabelText("Serviço"), cutId);
  change(modal.getByLabelText("Forma de pagamento"), "pix");
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível registrar o atendimento."),
  ).toBeVisible();
  fireEvent.click(submit);
  expect(await modal.findByText("O preço do serviço mudou.")).toBeVisible();
  expect(modal.getByText(/^Valor: R\$\s45,00$/)).toBeVisible();
  expect(modal.getByLabelText("Forma de pagamento")).toHaveValue("pix");
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento registrado")).toBeVisible();
  expect(posts[1]).toEqual(posts[0]);
  expect(posts[2].expected_price_cents).toBe(4500);
  expect(posts[2].operation_key).not.toBe(posts[0].operation_key);
});

test("mostra o novo preço de referência e preserva o valor cobrado editado", async () => {
  const posts = renderAgenda({
    replies: [
      refused("price_changed", 409, { current_price_cents: 4500 }),
      registered,
    ],
  });
  const { modal, submit } = await openForm();
  change(modal.getByLabelText("Serviço"), cutId);
  change(modal.getByLabelText("Profissional"), professionalId);
  change(modal.getByLabelText("Forma de pagamento"), "pix");
  change(modal.getByLabelText("Valor cobrado"), "35");

  fireEvent.click(submit);
  expect(await modal.findByText("O preço do serviço mudou.")).toBeVisible();
  expect(
    modal.getByText(/O preço atual do serviço é R\$\s45,00/),
  ).toBeVisible();
  expect(modal.getByLabelText("Valor cobrado")).toHaveValue("35");
  expect(posts).toHaveLength(1);

  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento registrado")).toBeVisible();
  expect(posts[1]).toMatchObject({
    expected_price_cents: 4500,
    charged_amount_cents: 3500,
    payment_method: "pix",
  });
});

test("mostra no horário a recusa de um instante futuro e preserva o rascunho", async () => {
  renderAgenda({
    owner: false,
    replies: [
      refused("validation_failed", 400, {
        fields: [
          {
            field: "occurred_at",
            code: "future_occurrence",
            message: "Informe um horário que já passou.",
          },
        ],
      }),
    ],
  });
  const { modal, submit } = await openForm();
  change(modal.getByLabelText("Serviço"), courtesyId);
  const time = modal.getByLabelText("Horário");
  change(time, "23:00");
  fireEvent.click(submit);
  expect(
    await modal.findByText("Informe um horário que já passou."),
  ).toBeVisible();
  expect(time).toBeInvalid();
  expect(time).toHaveValue("23:00");
  change(time, "");
  expect(submit).toBeDisabled();
  change(time, "09:00");
  expect(time).toBeValid();
  expect(submit).toBeEnabled();
});

test("profissional registra um atendimento de ontem", async () => {
  const posts = renderAgenda({ owner: false, replies: [registered] });
  const { modal, submit } = await openForm();
  const day = modal.getByLabelText("Dia");
  expect(day).toHaveValue(date);
  expect(
    within(day)
      .getAllByRole("option")
      .map((option) => option.textContent),
  ).toEqual(["Hoje, 04/01", "Ontem, 03/01"]);
  change(modal.getByLabelText("Serviço"), courtesyId);
  change(day, "2027-01-03");
  change(modal.getByLabelText("Horário"), "21:40");
  fireEvent.click(submit);
  expect(await modal.findByText(/Selecione essa data/)).toBeVisible();
  expect(posts[0].occurred_at).toBe("2027-01-03T21:40:00-03:00");
});

test("profissional escolhe o dia novamente quando a meia-noite passa com a modal aberta", async () => {
  const now = performance.now.bind(performance);
  let elapsed = 0;
  vi.spyOn(performance, "now").mockImplementation(() => now() + elapsed);
  const posts = renderAgenda({
    owner: false,
    replies: [
      refused("validation_failed", 400, {
        fields: [
          {
            field: "occurred_at",
            code: "outside_allowed_days",
            message: "Registre somente atendimentos de hoje ou de ontem.",
          },
        ],
      }),
      registered,
    ],
  });
  const { modal, submit } = await openForm();
  change(modal.getByLabelText("Serviço"), courtesyId);
  const day = modal.getByLabelText("Dia");
  change(day, "2027-01-03");
  // The agenda was read at 10:00 and the modal is sent after the next midnight.
  elapsed = 14 * 60 * 60 * 1000;
  fireEvent.click(submit);
  expect(
    await modal.findByText(
      "Registre somente atendimentos de hoje ou de ontem.",
    ),
  ).toBeVisible();
  expect(modal.getByText("Escolha o dia novamente.")).toBeVisible();
  expect(day).toHaveValue("");
  expect(
    within(day)
      .getAllByRole("option")
      .map((option) => option.textContent),
  ).toEqual(["Selecione", "Hoje, 05/01", "Ontem, 04/01"]);
  expect(submit).toBeDisabled();
  change(day, date);
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento registrado")).toBeVisible();
  expect(posts.map(({ occurred_at }) => occurred_at)).toEqual([
    "2027-01-03T10:00:00-03:00",
    `${date}T10:00:00-03:00`,
  ]);
});

test("mantém a tentativa incerta ao fechar a modal e atualiza a Agenda", async () => {
  const posts = renderAgenda({
    owner: false,
    replies: [refused("internal_error", 503), registered],
  });
  const agendaReads = () =>
    vi
      .mocked(fetch)
      .mock.calls.filter(([url]) =>
        String(url).startsWith("/api/v1/appointments?"),
      ).length;
  let { modal, submit } = await openForm();
  change(modal.getByLabelText("Serviço"), cutId);
  change(modal.getByLabelText("Forma de pagamento"), "pix");
  change(modal.getByLabelText("Dia"), "2027-01-03");
  change(modal.getByLabelText("Horário"), "19:05");
  change(modal.getByLabelText("Nome do cliente"), "Cliente fictício");
  change(modal.getByLabelText("Telefone"), "1100000000");
  fireEvent.click(submit);
  expect(
    await modal.findByText("Não foi possível registrar o atendimento."),
  ).toBeVisible();
  const reads = agendaReads();
  fireEvent.click(modal.getByRole("button", { name: "Cancelar" }));
  expect(
    screen.queryByRole("dialog", { name: "Registrar atendimento" }),
  ).not.toBeInTheDocument();
  await waitFor(() => expect(agendaReads()).toBe(reads + 1));

  ({ modal, submit } = await openForm());
  expect(
    modal.getByText("A última tentativa pode ter sido registrada."),
  ).toBeVisible();
  expect(modal.getByLabelText("Serviço")).toHaveValue(cutId);
  expect(modal.getByLabelText("Dia")).toHaveValue("2027-01-03");
  expect(modal.getByLabelText("Horário")).toHaveValue("19:05");
  expect(modal.getByLabelText("Nome do cliente")).toHaveValue(
    "Cliente fictício",
  );
  fireEvent.click(submit);
  expect(await modal.findByText("Atendimento registrado")).toBeVisible();
  expect(posts[1]).toEqual(posts[0]);

  fireEvent.click(modal.getByRole("button", { name: "Fechar" }));
  ({ modal } = await openForm());
  expect(
    modal.queryByText("A última tentativa pode ter sido registrada."),
  ).not.toBeInTheDocument();
  expect(modal.getByLabelText("Serviço")).toHaveValue("");
});

test("recarrega as opções quando o serviço deixa de estar disponível", async () => {
  renderAgenda({ owner: false, replies: [refused("not_found", 404)] });
  const { modal, submit } = await openForm();
  change(modal.getByLabelText("Nome do cliente"), "Cliente fictício");
  change(modal.getByLabelText("Telefone"), "1100000000");
  change(modal.getByLabelText("Serviço"), courtesyId);
  fireEvent.click(submit);
  expect(
    await modal.findByText("O serviço não está mais disponível."),
  ).toBeVisible();
  expect(modal.getByLabelText("Serviço")).toHaveValue("");
  expect(modal.getByLabelText("Nome do cliente")).toHaveValue(
    "Cliente fictício",
  );
});

test("bloqueia o envio quando o acesso expira com a modal aberta", async () => {
  renderAgenda({ owner: false, replies: [refused("read_only", 403)] });
  const { modal, submit } = await openForm();
  change(modal.getByLabelText("Serviço"), courtesyId);
  fireEvent.click(submit);
  expect(await modal.findByText("Modo somente leitura")).toBeVisible();
  expect(submit).toBeDisabled();
  fireEvent.click(modal.getByRole("button", { name: "Cancelar" }));
  expect(
    screen.getByRole("button", { name: "Registrar atendimento" }),
  ).toBeDisabled();
});

test.each([
  ["a API anterior não lista atendimentos", { walk_ins: undefined }],
  ["o acesso está expirado", { can_write: false }],
])("mantém o registro indisponível quando %s", async (_scenario, page) => {
  renderAgenda({ page });
  expect(
    await screen.findByText("Nenhum agendamento ou atendimento neste dia."),
  ).toBeVisible();
  expect(
    screen.getByRole("button", { name: "Registrar atendimento" }),
  ).toBeDisabled();
});

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
