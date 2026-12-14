-- name: GetSubscriptionTerms :one
SELECT price_id, interval_months, amount_cents, currency
FROM subscriptions
WHERE id = $1 AND establishment_id = $2;
