-- name: GetSubscriptionTerms :one
SELECT price_id, interval_months, amount_cents, currency
FROM subscriptions
WHERE id = $1 AND establishment_id = $2;

-- name: GetSubscriptionEstablishmentTimeZone :one
SELECT time_zone FROM establishments WHERE id = $1;

-- name: GetLatestSubscription :one
SELECT id, price_id, interval_months, amount_cents, currency, auto_renew, next_attempt_at, close_reason
FROM subscriptions
WHERE establishment_id = $1
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: LockSubscriptionEstablishment :one
SELECT time_zone FROM establishments WHERE id = $1 FOR NO KEY UPDATE;

-- name: LockOpenSubscription :one
SELECT id, auto_renew FROM subscriptions WHERE establishment_id = $1 AND closed_at IS NULL FOR UPDATE;

-- name: LockSubscriptionForRenewalChange :one
SELECT auto_renew, closed_at FROM subscriptions WHERE id = $1 AND establishment_id = $2 FOR UPDATE;

-- name: SetSubscriptionAutoRenewal :exec
UPDATE subscriptions SET auto_renew = $3, next_attempt_at = $4 WHERE id = $1 AND establishment_id = $2;

-- name: RecordSubscriptionAutoRenewalChange :exec
INSERT INTO subscription_auto_renewal_changes (subscription_id, establishment_id, period_id, changed_by, auto_renew, changed_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetLatestSubscriptionPeriod :one
SELECT id, starts_at, ends_at
FROM subscription_periods
WHERE subscription_id = $1 AND establishment_id = $2
ORDER BY ends_at DESC LIMIT 1;

-- name: FindSubscriptionPurchase :one
SELECT contract.id AS subscription_id, period.id AS period_id, contract.price_id, contract.interval_months,
       contract.amount_cents, contract.currency, period.starts_at, period.ends_at
FROM subscription_operations AS operation
JOIN subscriptions AS contract ON contract.id = operation.subscription_id AND contract.establishment_id = operation.establishment_id
JOIN subscription_periods AS period ON period.operation_id = operation.id AND period.establishment_id = operation.establishment_id
WHERE operation.id = $1 AND operation.establishment_id = $2 AND operation.kind = 'initial';

-- name: LockCurrentSubscriptionPrice :one
SELECT price.amount_cents, price.currency, plan_option.interval_months
FROM subscription_plan_prices AS price
JOIN subscription_plan_options AS plan_option ON plan_option.id = price.option_id
WHERE price.id = $1 AND price.current
FOR SHARE OF price, plan_option;

-- name: CloseSubscription :exec
UPDATE subscriptions SET auto_renew = false, next_attempt_at = NULL,
    closed_at = $3, close_reason = $4
WHERE id = $1 AND establishment_id = $2 AND closed_at IS NULL;

-- name: InsertSubscription :one
INSERT INTO subscriptions (establishment_id, created_by, price_id, interval_months, amount_cents, currency, created_at, next_attempt_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: InsertSubscriptionOperation :exec
INSERT INTO subscription_operations (id, subscription_id, establishment_id, kind, previous_period_id, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: InsertSubscriptionChargeAttempt :exec
INSERT INTO subscription_charge_attempts (operation_id, subscription_id, establishment_id, attempt_number, decision, decided_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: InsertSubscriptionPeriod :one
INSERT INTO subscription_periods (subscription_id, establishment_id, operation_id, starts_at, ends_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING id;
