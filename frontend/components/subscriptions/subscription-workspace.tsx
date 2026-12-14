"use client";

import { useEffect, useRef, useState } from "react";

import { useAuthSession } from "@/components/session/auth-provider/auth-provider";
import { OwnerPanelPage } from "@/components/session/owner-panel-shell/owner-panel-page";
import { Button, Feedback, SegmentedControl } from "@/components/ui";
import type { ApiResult } from "@/lib/api/client";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  isSubscriptionCatalog,
  isSubscriptionOverview,
  readSubscription,
  readSubscriptionCatalog,
  subscriptionStatusLabels,
  type SubscriptionOption,
  type SubscriptionOverview,
} from "@/lib/subscriptions/subscription-api";
import {
  intervalDescription,
  intervalLabel,
  subscriptionDateTime,
} from "@/lib/subscriptions/subscription-display";

import { SubscriptionActions } from "./subscription-actions";
import styles from "./subscription-workspace.module.css";

type Read<T> =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "ready"; data: T };
type Catalog = { options: SubscriptionOption[] };
type Notice = {
  title: string;
  description: string;
  variant: "success" | "warning";
};

export function SubscriptionWorkspace() {
  const { state } = useAuthSession();
  if (state.status !== "authenticated") return null;
  const { establishment_id, user_id } = state.principal;
  return (
    <SubscriptionContent key={JSON.stringify([establishment_id, user_id])} />
  );
}

function SubscriptionContent() {
  const [overview, setOverview] = useState<Read<SubscriptionOverview>>({
    status: "loading",
  });
  const [catalog, setCatalog] = useState<Read<Catalog>>({ status: "loading" });
  const [reload, setReload] = useState(0);
  const [selectedOption, setSelectedOption] = useState<SubscriptionOption>();
  const [notice, setNotice] = useState<Notice>();
  const titleRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    void settleRead(
      readSubscription(signal),
      isSubscriptionOverview,
      signal,
      setOverview,
    );
    void settleRead(
      readSubscriptionCatalog(signal),
      isSubscriptionCatalog,
      signal,
      setCatalog,
    );
    return () => controller.abort();
  }, [reload]);

  function retry() {
    setOverview({ status: "loading" });
    setCatalog({ status: "loading" });
    setReload((previous) => previous + 1);
  }

  if (overview.status === "unauthorized" || catalog.status === "unauthorized")
    return null;

  const options = catalog.status === "ready" ? catalog.data.options : [];
  const selected =
    options.find(
      (option) =>
        option.plan_id === selectedOption?.plan_id &&
        option.interval_months === selectedOption?.interval_months,
    ) ?? options[0];
  const multiplePlans =
    new Set(options.map((option) => option.plan_id)).size > 1;

  return (
    <OwnerPanelPage
      title="Assinatura"
      titleRef={titleRef}
      description="Consulte o acesso e os preços do seu estabelecimento."
    >
      {notice && (
        <Feedback title={notice.title} variant={notice.variant}>
          {notice.description}
        </Feedback>
      )}
      {overview.status === "loading" && (
        <p role="status">Consultando assinatura…</p>
      )}
      {overview.status === "error" && (
        <Feedback
          title="Consulta indisponível"
          variant="error"
          action={
            <Button type="button" variant="secondary" onClick={retry}>
              Tentar novamente
            </Button>
          }
        >
          Não foi possível consultar a assinatura.
        </Feedback>
      )}
      {overview.status === "ready" && (
        <>
          <SubscriptionStatus overview={overview.data} />
          {["none", "expired", "declined"].includes(overview.data.status) && (
            <section
              className={styles.panel}
              aria-labelledby="subscription-options"
            >
              <h2 id="subscription-options">Opções de assinatura</h2>
              {catalog.status === "loading" && (
                <p role="status">Consultando preços…</p>
              )}
              {catalog.status === "error" && (
                <Feedback
                  title="Preços indisponíveis"
                  variant="error"
                  action={
                    <Button type="button" variant="secondary" onClick={retry}>
                      Tentar novamente
                    </Button>
                  }
                >
                  Não foi possível consultar os preços vigentes.
                </Feedback>
              )}
              {catalog.status === "ready" && !selected && (
                <p role="status">Nenhuma opção de assinatura disponível.</p>
              )}
              {selected && (
                <>
                  <SegmentedControl
                    label="Periodicidade"
                    value={selected.price_id}
                    onChange={(priceId) =>
                      setSelectedOption(
                        options.find((option) => option.price_id === priceId),
                      )
                    }
                    options={options.map((option) => ({
                      value: option.price_id,
                      label: multiplePlans
                        ? `${option.plan_name} • ${intervalLabel(option.interval_months)}`
                        : intervalLabel(option.interval_months),
                    }))}
                  />
                  <div className={styles.option} role="status">
                    <span>{selected.plan_name}</span>
                    <strong>
                      {formatOfferingPrice(selected.amount_cents)}
                    </strong>
                    <span>{intervalDescription(selected.interval_months)}</span>
                  </div>
                </>
              )}
            </section>
          )}
          <SubscriptionActions
            overview={overview.data}
            option={selected}
            fallbackFocusRef={titleRef}
            onPurchased={() => {
              setNotice({
                title: "Assinatura confirmada",
                description: "A contratação foi aprovada.",
                variant: "success",
              });
              retry();
            }}
            onChanged={(data, enabled) => {
              setOverview({ status: "ready", data });
              setNotice(
                enabled
                  ? {
                      title: "Renovação retomada",
                      description:
                        data.billing_mode === "simulated"
                          ? "A assinatura voltará a renovar automaticamente."
                          : "A retomada foi registrada. A cobrança está indisponível.",
                      variant: "success",
                    }
                  : {
                      title: "Renovação cancelada",
                      description: "O cancelamento preserva o período já pago.",
                      variant: "success",
                    },
              );
            }}
            onRefresh={(reason, option) => {
              if (option) setSelectedOption(option);
              setNotice(
                reason === "price"
                  ? {
                      title: "Preço atualizado",
                      description:
                        "Confira e confirme o novo valor antes de contratar.",
                      variant: "warning",
                    }
                  : {
                      title: "Situação atualizada",
                      description:
                        "Confira a situação da assinatura antes de tentar novamente.",
                      variant: "warning",
                    },
              );
              retry();
            }}
          />
        </>
      )}
    </OwnerPanelPage>
  );
}

function SubscriptionStatus({ overview }: { overview: SubscriptionOverview }) {
  const { subscription, trial, time_zone: zone } = overview;
  const dateTime = subscriptionDateTime(zone);
  const renewal = subscription?.next_renewal_at;
  return (
    <section className={styles.panel} aria-labelledby="subscription-status">
      <h2 id="subscription-status">
        {subscriptionStatusLabels[overview.status]}
      </h2>
      {overview.billing_mode === "simulated" ? (
        <p>Cobrança simulada.</p>
      ) : (
        <p>Cobrança indisponível.</p>
      )}
      {!overview.can_write && (
        <Feedback title="Acesso expirado" variant="warning">
          Seu painel está em modo somente leitura.
        </Feedback>
      )}
      {overview.status === "renewal_pending" &&
        overview.billing_mode === "simulated" && (
          <p>A renovação será tentada novamente.</p>
        )}
      {overview.status === "declined" && overview.can_subscribe && (
        <p>Faça uma nova contratação para recuperar o acesso.</p>
      )}
      <dl className={styles.details}>
        {trial && (
          <div>
            <dt>
              {trial.status === "active"
                ? "Fim do período de avaliação"
                : "Período de avaliação encerrado em"}
            </dt>
            <dd>
              <time dateTime={trial.ends_at}>
                {dateTime.format(new Date(trial.ends_at))}
              </time>
            </dd>
          </div>
        )}
        {subscription && (
          <>
            <div>
              <dt>Valor contratado</dt>
              <dd>
                {formatOfferingPrice(subscription.amount_cents)}{" "}
                {intervalDescription(subscription.interval_months)}
              </dd>
            </div>
            <div>
              <dt>Fim do período pago</dt>
              <dd>
                <time dateTime={subscription.current_period_end}>
                  {dateTime.format(new Date(subscription.current_period_end))}
                </time>
              </dd>
            </div>
            {renewal && overview.billing_mode === "simulated" && (
              <div>
                <dt>
                  {overview.status === "renewal_pending"
                    ? "Próxima tentativa"
                    : "Próxima renovação"}
                </dt>
                <dd>
                  <time dateTime={renewal}>
                    {dateTime.format(new Date(renewal))}
                  </time>
                </dd>
              </div>
            )}
          </>
        )}
      </dl>
    </section>
  );
}

async function settleRead<T>(
  request: Promise<ApiResult<T>>,
  valid: (value: unknown) => value is T,
  signal: AbortSignal,
  set: (read: Read<T>) => void,
) {
  try {
    const result = await request;
    if (signal.aborted) return;
    if (result.status === 401) set({ status: "unauthorized" });
    else if (result.state === "success" && valid(result.data))
      set({ status: "ready", data: result.data });
    else set({ status: "error" });
  } catch {
    if (!signal.aborted) set({ status: "error" });
  }
}
