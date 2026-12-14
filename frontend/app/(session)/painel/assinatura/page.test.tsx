import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";

import {
  AuthProvider,
  useAuthSession,
} from "@/components/session/auth-provider/auth-provider";
import type { components } from "@/types/generated/api";

import SubscriptionPage from "./page";

type Overview = components["schemas"]["SubscriptionOverview"];
type Catalog = components["schemas"]["SubscriptionCatalog"];
type Option = Catalog["options"][number];
type Purchase = components["schemas"]["SubscriptionPurchase"];

const replace = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));

const owner = {
  user_id: "4bb49346-9b95-419c-a7bd-4a2e2a8728ef",
  establishment_id: "076bbdc4-ab97-4e38-8fd6-5af7b0d52daf",
  email: "owner@example.test",
  role: "owner",
  password_change_required: false,
};

const trial = {
  status: "active",
  starts_at: "2026-12-21T01:00:00Z",
  ends_at: "2027-01-04T01:00:00Z",
} as const;

const overview: Overview = {
  status: "none",
  billing_mode: "simulated",
  time_zone: "America/Sao_Paulo",
  trial,
  subscription: null,
  can_subscribe: true,
  can_cancel: false,
  can_resume: false,
  can_write: true,
};

const monthly = {
  plan_id: "4424b59d-d32e-4584-80d0-195f8e6e6a7d",
  plan_name: "Plano completo",
  price_id: "db39e571-1428-4847-84a7-bbe11609a11d",
  interval_months: 1,
  amount_cents: 2000,
  currency: "BRL",
} as const;

const annual = {
  ...monthly,
  price_id: "60ebc91d-27f9-4e91-8901-c5871a996ecf",
  interval_months: 12,
  amount_cents: 20000,
};

const catalog: Catalog = { options: [monthly, annual] };

const pendingOverview: Overview = {
  ...overview,
  status: "renewal_pending",
  trial: { ...trial, status: "expired" },
  can_subscribe: false,
  can_cancel: true,
  can_write: false,
  subscription: {
    ...monthly,
    id: owner.user_id,
    current_period_id: owner.establishment_id,
    auto_renew: true,
    current_period_start: "2026-11-25T14:00:00Z",
    current_period_end: "2026-12-25T14:00:00Z",
    next_renewal_at: "2026-12-25T14:01:00Z",
  },
};

function mockRequests(
  override?: (
    path: string,
    options?: RequestInit,
  ) => Response | Promise<Response> | undefined,
) {
  return vi
    .spyOn(globalThis, "fetch")
    .mockImplementation(async (input, options) => {
      const path = String(input);
      const changed = override?.(path, options);
      if (changed) return changed;
      if (path === "/api/v1/auth/me") return Response.json(owner);
      if (path === "/api/v1/subscription") return Response.json(overview);
      if (path === "/api/v1/subscription-plans") return Response.json(catalog);
      throw new Error(`Unexpected request: ${path}`);
    });
}

function renderPage() {
  return render(
    <AuthProvider>
      <SubscriptionPage />
    </AuthProvider>,
  );
}

afterEach(() => {
  document.cookie = "__Secure-barbershop_csrf=; Max-Age=0; Secure; Path=/";
  vi.restoreAllMocks();
  replace.mockReset();
});

function paidOverview(option: Option = monthly): Overview {
  return {
    ...pendingOverview,
    status: "active",
    can_write: true,
    subscription: {
      ...pendingOverview.subscription!,
      ...option,
      next_renewal_at: pendingOverview.subscription!.current_period_end,
    },
  };
}

function confirmedPurchase(option: Option): Purchase {
  const subscription = paidOverview(option).subscription!;
  return {
    subscription_id: subscription.id,
    period_id: subscription.current_period_id,
    starts_at: subscription.current_period_start,
    ends_at: subscription.current_period_end,
    price_id: option.price_id,
    amount_cents: option.amount_cents,
    interval_months: option.interval_months,
    currency: option.currency,
  };
}

test.each([monthly, annual])(
  "confirms the chosen subscription for $interval_months months with CSRF",
  async (option) => {
    document.cookie = "__Secure-barbershop_csrf=fixture-csrf; Secure; Path=/";
    let subscribed = false;
    const requests = mockRequests((path, options) => {
      if (path === "/api/v1/subscriptions" && options?.method === "POST") {
        expect(new Headers(options.headers).get("X-CSRF-Token")).toBe(
          "fixture-csrf",
        );
        const payload = JSON.parse(String(options.body));
        expect(payload).toEqual({
          price_id: option.price_id,
          operation_key: expect.any(String),
        });
        subscribed = true;
        return Response.json(confirmedPurchase(option), { status: 201 });
      }
      if (path === "/api/v1/subscription" && subscribed)
        return Response.json(paidOverview(option));
    });
    renderPage();
    const annualChoice = await screen.findByRole("button", { name: "Anual" });
    if (option === annual) fireEvent.click(annualChoice);
    const button = screen.getByRole("button", { name: "Assinar" });
    button.focus();
    fireEvent.click(button);
    const modal = screen.getByRole("dialog", { name: "Confirmar assinatura" });
    expect(
      within(modal).getByText(new RegExp(`${option.amount_cents / 100},00`)),
    ).toBeVisible();
    expect(within(modal).getByText(/renovação automática/i)).toBeVisible();
    expect(within(modal).getByText(/cobrança simulada/i)).toBeVisible();
    const confirm = within(modal).getByRole("button", { name: "Confirmar" });
    fireEvent.click(confirm);
    fireEvent.click(confirm);
    expect(
      await screen.findByRole("heading", { name: "Assinatura ativa" }),
    ).toBeVisible();
    expect(screen.getByText("Assinatura confirmada")).toBeVisible();
    expect(
      requests.mock.calls.filter(([path]) => path === "/api/v1/subscriptions"),
    ).toHaveLength(1);
  },
);

test("retains the operation key when reattempting a purchase after a lost response", async () => {
  const keys: string[] = [];
  mockRequests((path, options) => {
    if (path === "/api/v1/subscription") {
      if (keys.length > 1) return Response.json(paidOverview());
      return Response.json({
        ...pendingOverview,
        status: "declined",
        can_subscribe: true,
        can_cancel: false,
      });
    }
    if (path === "/api/v1/subscriptions") {
      keys.push(JSON.parse(String(options?.body)).operation_key);
      if (keys.length === 1) return Promise.reject(new TypeError("offline"));
      return Response.json(confirmedPurchase(monthly), { status: 201 });
    }
  });
  renderPage();
  const trigger = await screen.findByRole("button", { name: "Recontratar" });
  trigger.focus();
  fireEvent.click(trigger);
  fireEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Confirmar",
    }),
  );
  expect(
    await screen.findByRole("alert", { name: "Não foi possível concluir" }),
  ).toBeVisible();
  fireEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", { name: "Voltar" }),
  );
  expect(trigger).toHaveFocus();
  fireEvent.click(trigger);
  fireEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Confirmar",
    }),
  );
  expect(await screen.findByText("Assinatura confirmada")).toBeVisible();
  expect(keys).toEqual([expect.any(String), keys[0]]);
});

test("applies the confirmed cancellation and resumption without another GET", async () => {
  const changes: boolean[] = [];
  const state = paidOverview();
  const requests = mockRequests((path, options) => {
    if (path === "/api/v1/subscription") return Response.json(state);
    if (path.endsWith("/auto-renewal")) {
      expect(path).toBe(
        "/api/v1/subscriptions/" + state.subscription!.id + "/auto-renewal",
      );
      expect(options?.method).toBe("PUT");
      const body = JSON.parse(String(options?.body));
      expect(body.expected_period_id).toBe(
        state.subscription!.current_period_id,
      );
      changes.push(body.auto_renew);
      if (body.auto_renew) return Response.json(state);
      return Response.json({
        ...state,
        status: "cancellation_scheduled",
        can_cancel: false,
        can_resume: true,
        subscription: {
          ...state.subscription!,
          auto_renew: false,
          next_renewal_at: null,
        },
      });
    }
  });
  renderPage();
  fireEvent.click(
    await screen.findByRole("button", { name: "Cancelar renovação" }),
  );
  const dialog = screen.getByRole("dialog", { name: "Cancelar renovação" });
  expect(within(dialog).getByText(/25\/12\/2026/)).toBeVisible();
  fireEvent.click(within(dialog).getByRole("button", { name: "Confirmar" }));
  expect(
    await screen.findByRole("heading", { name: "Cancelamento programado" }),
  ).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Retomar renovação" }));
  fireEvent.click(
    within(screen.getByRole("dialog", { name: "Retomar renovação" })).getByRole(
      "button",
      { name: "Confirmar" },
    ),
  );
  expect(
    await screen.findByRole("heading", { name: "Assinatura ativa" }),
  ).toBeVisible();
  expect(changes).toEqual([false, true]);
  expect(
    requests.mock.calls.filter(([path]) => path === "/api/v1/subscription"),
  ).toHaveLength(1);
});

test("requests explicit confirmation of a newly published price for the selected interval", async () => {
  const replacement = {
    ...annual,
    price_id: owner.user_id,
    amount_cents: 21000,
  };
  let obsolete = false;
  const requests = mockRequests((path) => {
    if (path === "/api/v1/subscription-plans" && obsolete)
      return Response.json({ options: [monthly, replacement] });
    if (path === "/api/v1/subscriptions") {
      obsolete = true;
      return Response.json(
        {
          code: "subscription_price_changed",
          message: "Preço atualizado",
          request_id: "fixture",
        },
        { status: 409 },
      );
    }
  });
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "Anual" }));
  fireEvent.click(screen.getByRole("button", { name: "Assinar" }));
  fireEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Confirmar",
    }),
  );
  expect(await screen.findByText("Preço atualizado")).toBeVisible();
  expect(await screen.findByText(/R\$\s*210,00/)).toBeVisible();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(
    requests.mock.calls.filter(([path]) => path === "/api/v1/subscriptions"),
  ).toHaveLength(1);
});

test("keeps the original default option when the updated catalog adds another plan first", async () => {
  const updated = { ...monthly, price_id: owner.user_id, amount_cents: 2500 };
  const newPlan = {
    ...monthly,
    plan_id: owner.establishment_id,
    plan_name: "Outro plano",
    price_id: annual.plan_id,
    amount_cents: 1000,
  };
  let refresh = false;
  mockRequests((path) => {
    if (path === "/api/v1/subscription-plans" && refresh)
      return Response.json({ options: [newPlan, updated, annual] });
    if (path === "/api/v1/subscriptions") {
      refresh = true;
      return Response.json(
        {
          code: "subscription_price_changed",
          message: "Preço atualizado",
          request_id: "fixture",
        },
        { status: 409 },
      );
    }
  });
  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "Assinar" }));
  fireEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Confirmar",
    }),
  );
  expect(
    await screen.findByRole("button", { name: "Plano completo • Mensal" }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText(/R\$\s*25,00/)).toBeVisible();
});

test("records resumption without promising a renewal date while billing is disabled", async () => {
  const state = { ...paidOverview(), billing_mode: "disabled" } as const;
  mockRequests((path) => {
    if (path === "/api/v1/subscription")
      return Response.json({
        ...state,
        status: "cancellation_scheduled",
        can_cancel: false,
        can_resume: true,
        subscription: {
          ...state.subscription!,
          auto_renew: false,
          next_renewal_at: null,
        },
      });
    if (path.endsWith("/auto-renewal")) return Response.json(state);
  });
  renderPage();
  fireEvent.click(
    await screen.findByRole("button", { name: "Retomar renovação" }),
  );
  const modal = within(screen.getByRole("dialog"));
  expect(modal.getByText(/cobrança está indisponível/i)).toBeVisible();
  expect(modal.queryByText(/renovação está prevista/i)).not.toBeInTheDocument();
  fireEvent.click(modal.getByRole("button", { name: "Confirmar" }));
  expect(
    await screen.findByText(
      "A retomada foi registrada. A cobrança está indisponível.",
    ),
  ).toBeVisible();
});

test("shows the owner the trial in the establishment time zone and lets them compare periods", async () => {
  mockRequests();
  renderPage();
  const heading = await screen.findByRole("heading", { name: "Assinatura" });
  expect(heading).toBeVisible();
  expect(screen.getByRole("link", { name: "Assinatura" })).toHaveAttribute(
    "aria-current",
    "page",
  );
  expect(await screen.findByText(/03\/01\/2027/)).toBeVisible();
  expect(screen.getByText("Cobrança simulada.")).toBeVisible();
  const options = await screen.findByRole("group", { name: "Periodicidade" });
  expect(
    within(options).getByRole("button", { name: "Mensal" }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText(/R\$\s*20,00/)).toBeVisible();
  fireEvent.click(within(options).getByRole("button", { name: "Anual" }));
  expect(screen.getByRole("button", { name: "Anual" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  expect(screen.getByText(/R\$\s*200,00/)).toBeVisible();
});

test("keeps the page available to the owner after access expires and retries a temporary failure", async () => {
  let fail = true;
  mockRequests((path) => {
    if (path !== "/api/v1/subscription") return;
    if (fail) return new Response(null, { status: 503 });
    return Response.json({
      ...overview,
      trial: { ...trial, status: "expired" },
      can_write: false,
    });
  });
  renderPage();
  expect(
    await screen.findByRole("alert", { name: "Consulta indisponível" }),
  ).toBeVisible();
  fail = false;
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  expect(await screen.findByText("Acesso expirado")).toBeVisible();
  expect(screen.getByRole("button", { name: "Mensal" })).toBeVisible();
});

test("never loads subscription data for the professional", async () => {
  const request = mockRequests((path) =>
    path === "/api/v1/auth/me"
      ? Response.json({ ...owner, role: "professional" })
      : undefined,
  );
  renderPage();
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/testes"));
  expect(request.mock.calls.map(([path]) => path)).toEqual(["/api/v1/auth/me"]);
});

test("shows the contracted terms and next attempt when a renewal is pending", async () => {
  mockRequests((path) => {
    if (path === "/api/v1/subscription-plans")
      return new Response(null, { status: 503 });
    if (path !== "/api/v1/subscription") return;
    return Response.json(pendingOverview);
  });
  renderPage();
  expect(
    await screen.findByRole("heading", { name: "Renovação pendente" }),
  ).toBeVisible();
  expect(screen.getByText("A renovação será tentada novamente.")).toBeVisible();
  expect(screen.getByText("Próxima tentativa")).toBeVisible();
  expect(screen.getByText(/R\$\s*20,00 por mês/)).toBeVisible();
});

test("uses effective write access and omits retry messaging when billing is disabled", async () => {
  mockRequests((path) =>
    path === "/api/v1/subscription"
      ? Response.json({
          ...pendingOverview,
          can_write: true,
          billing_mode: "disabled",
        })
      : undefined,
  );
  renderPage();
  expect(await screen.findByText("Cobrança indisponível.")).toBeVisible();
  expect(screen.queryByText("Acesso expirado")).not.toBeInTheDocument();
  expect(
    screen.queryByText("A renovação será tentada novamente."),
  ).not.toBeInTheDocument();
  expect(screen.queryByText("Próxima tentativa")).not.toBeInTheDocument();
});

test("removes protected content after a subscription request returns 401", async () => {
  mockRequests((path) =>
    path === "/api/v1/subscription-plans"
      ? new Response(null, { status: 401 })
      : undefined,
  );
  renderPage();
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/login"));
  expect(
    screen.queryByRole("heading", { name: "Assinatura" }),
  ).not.toBeInTheDocument();
});

test("discards an old response after the owner changes", async () => {
  let nextOwner = false;
  let completeFirst!: (response: Response) => void;
  const first = new Promise<Response>((resolve) => {
    completeFirst = resolve;
  });
  const requests = mockRequests((path) => {
    if (path === "/api/v1/auth/me" && nextOwner)
      return Response.json({
        ...owner,
        user_id: monthly.price_id,
        establishment_id: annual.price_id,
      });
    if (path === "/api/v1/subscription")
      return nextOwner
        ? Response.json({ ...overview, trial: null, can_write: false })
        : first;
  });
  function ReloadSession() {
    const { reload } = useAuthSession();
    return (
      <button type="button" onClick={() => void reload()}>
        Trocar sessão
      </button>
    );
  }
  render(
    <AuthProvider>
      <ReloadSession />
      <SubscriptionPage />
    </AuthProvider>,
  );
  await waitFor(() =>
    expect(requests).toHaveBeenCalledWith(
      "/api/v1/subscription",
      expect.anything(),
    ),
  );
  nextOwner = true;
  fireEvent.click(screen.getByRole("button", { name: "Trocar sessão" }));
  expect(await screen.findByText("Acesso expirado")).toBeVisible();
  await act(async () => completeFirst(Response.json(overview)));
  expect(screen.queryByText(/03\/01\/2027/)).not.toBeInTheDocument();
});
