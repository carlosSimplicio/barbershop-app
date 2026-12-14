"use client";

import { useRef, useState, type RefObject } from "react";

import { Button, Feedback, Modal, ModalActions } from "@/components/ui";
import { useMutationRequest } from "@/lib/api/use-mutation-request/use-mutation-request";
import { formatOfferingPrice } from "@/lib/catalog/money";
import {
  createSubscription,
  isConfirmedPurchase,
  isSubscriptionOverview,
  updateAutoRenewal,
  type SubscriptionOption,
  type SubscriptionOverview,
} from "@/lib/subscriptions/subscription-api";
import {
  intervalDescription,
  subscriptionDateTime,
} from "@/lib/subscriptions/subscription-display";

import styles from "./subscription-workspace.module.css";

type SubscriptionAction =
  | { kind: "purchase"; option: SubscriptionOption; operationKey: string }
  | {
      kind: "renewal";
      enabled: boolean;
      subscription: NonNullable<SubscriptionOverview["subscription"]>;
    };

type SubscriptionActionsProps = {
  overview: SubscriptionOverview;
  option?: SubscriptionOption;
  fallbackFocusRef: RefObject<HTMLElement | null>;
  onPurchased: () => void;
  onChanged: (overview: SubscriptionOverview, autoRenew: boolean) => void;
  onRefresh: (reason: "price" | "state", option?: SubscriptionOption) => void;
};

const mutationError = "Tente confirmar novamente.";

export function SubscriptionActions({
  overview,
  option,
  fallbackFocusRef,
  onPurchased,
  onChanged,
  onRefresh,
}: SubscriptionActionsProps) {
  const [action, setAction] = useState<SubscriptionAction>();
  const [error, setError] = useState<string>();
  const operationKeys = useRef(new Map<string, string>());
  const { begin, submitting, isPending } = useMutationRequest();
  const subscription = overview.subscription;

  function close() {
    if (isPending()) return;
    setAction(undefined);
    setError(undefined);
  }

  function openPurchase(option: SubscriptionOption) {
    const operationKey =
      operationKeys.current.get(option.price_id) ?? crypto.randomUUID();
    operationKeys.current.set(option.price_id, operationKey);
    setAction({ kind: "purchase", option, operationKey });
  }

  async function confirm() {
    if (!action) return;
    const request = begin();
    if (!request) return;
    setError(undefined);
    try {
      const result =
        action.kind === "purchase"
          ? await createSubscription(
              action.option.price_id,
              action.operationKey,
              request.signal,
            )
          : await updateAutoRenewal(
              action.subscription.id,
              action.subscription.current_period_id,
              action.enabled,
              request.signal,
            );
      if (request.signal.aborted || result.status === 401) return;
      if (result.state === "error") {
        const code = result.error.code;
        if (
          code === "subscription_price_changed" &&
          action.kind === "purchase"
        ) {
          operationKeys.current.delete(action.option.price_id);
          setAction(undefined);
          onRefresh("price", action.option);
        } else if (
          [
            "subscription_state_changed",
            "subscription_in_progress",
            "subscription_not_found",
          ].includes(code)
        ) {
          setAction(undefined);
          onRefresh("state");
        } else {
          setError(mutationError);
        }
        return;
      }
      if (result.state !== "success") {
        setError(mutationError);
      } else if (
        action.kind === "purchase" &&
        result.status === 201 &&
        isConfirmedPurchase(result.data, action.option)
      ) {
        operationKeys.current.delete(action.option.price_id);
        setAction(undefined);
        onPurchased();
      } else if (
        action.kind === "renewal" &&
        result.status === 200 &&
        isSubscriptionOverview(result.data) &&
        result.data.subscription?.id === action.subscription.id &&
        result.data.subscription.current_period_id ===
          action.subscription.current_period_id &&
        result.data.subscription.auto_renew === action.enabled
      ) {
        setAction(undefined);
        onChanged(result.data, action.enabled);
      } else {
        setError(mutationError);
      }
    } catch {
      if (!request.signal.aborted) setError(mutationError);
    } finally {
      request.finish();
    }
  }

  const renewalLabel = overview.can_resume
    ? "Retomar renovação"
    : "Cancelar renovação";
  const canRenewalChange =
    subscription && (overview.can_cancel || overview.can_resume);
  const canPurchase =
    option && overview.can_subscribe && overview.billing_mode === "simulated";
  if (!canPurchase && !canRenewalChange && !action) return null;

  return (
    <>
      <div className={styles.actions}>
        {canPurchase && (
          <Button aria-haspopup="dialog" onClick={() => openPurchase(option)}>
            {overview.status === "none" ? "Assinar" : "Recontratar"}
          </Button>
        )}
        {canRenewalChange && (
          <Button
            variant="secondary"
            aria-haspopup="dialog"
            onClick={() =>
              setAction({
                kind: "renewal",
                enabled: overview.can_resume,
                subscription,
              })
            }
          >
            {renewalLabel}
          </Button>
        )}
      </div>
      {action && (
        <Modal
          open
          title={
            action.kind === "purchase" ? "Confirmar assinatura" : renewalLabel
          }
          onClose={close}
          closeDisabled={submitting}
          fallbackFocusRef={fallbackFocusRef}
        >
          <ActionDetails action={action} overview={overview} />
          {error && (
            <Feedback title="Não foi possível concluir" variant="error">
              {error}
            </Feedback>
          )}
          <ModalActions compactOnNarrowScreens>
            <Button variant="secondary" disabled={submitting} onClick={close}>
              Voltar
            </Button>
            <Button disabled={submitting} onClick={() => void confirm()}>
              {submitting ? "Confirmando…" : "Confirmar"}
            </Button>
          </ModalActions>
        </Modal>
      )}
    </>
  );
}

function ActionDetails({
  action,
  overview,
}: {
  action: SubscriptionAction;
  overview: SubscriptionOverview;
}) {
  if (action.kind === "purchase") {
    return (
      <>
        <p>{action.option.plan_name}</p>
        <p>
          <strong>
            {formatOfferingPrice(action.option.amount_cents)}{" "}
            {intervalDescription(action.option.interval_months)}
          </strong>
        </p>
        <p>Cobrança simulada com renovação automática.</p>
      </>
    );
  }
  const end = subscriptionDateTime(overview.time_zone).format(
    new Date(action.subscription.current_period_end),
  );
  if (action.enabled) {
    return overview.billing_mode === "simulated" ? (
      <p>A próxima renovação está prevista para {end}.</p>
    ) : (
      <p>A retomada ficará registrada. A cobrança está indisponível.</p>
    );
  }
  if (overview.status === "renewal_pending")
    return (
      <p>
        O período pago terminou em {end}. As próximas tentativas serão
        canceladas.
      </p>
    );
  return <p>O acesso segue até {end}. A próxima renovação será cancelada.</p>;
}
