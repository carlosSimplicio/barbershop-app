-- name: ListCurrentSubscriptionPrices :many
SELECT plan.id AS plan_id, plan.name AS plan_name, price.id AS price_id,
       option.interval_months, price.currency, price.amount_cents
FROM subscription_plans AS plan
JOIN subscription_plan_options AS option ON option.plan_id = plan.id
JOIN subscription_plan_prices AS price ON price.option_id = option.id AND price.current
ORDER BY plan.name, plan.id, option.interval_months;
