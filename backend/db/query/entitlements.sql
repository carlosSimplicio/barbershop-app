-- name: GetTrialWindowByEstablishment :one
SELECT starts_at, ends_at
FROM establishment_trials
WHERE establishment_id = $1;

-- name: GetEstablishmentAccessWindows :one
SELECT trial.starts_at AS trial_starts_at, trial.ends_at AS trial_ends_at,
       paid.starts_at AS paid_starts_at, paid.ends_at AS paid_ends_at,
       (EXISTS (
           SELECT 1 FROM subscription_plan_rights AS plan_right
           JOIN subscription_plan_options AS plan_option ON plan_option.plan_id = plan_right.plan_id
           JOIN subscription_plan_prices AS price ON price.option_id = plan_option.id
           JOIN subscriptions AS contract ON contract.price_id = price.id
           WHERE contract.id = paid.subscription_id AND contract.establishment_id = establishment.id
             AND plan_right.code = sqlc.arg(access_right)::text
       ) OR EXISTS (
           SELECT 1 FROM subscription_items AS item
           WHERE item.subscription_id = paid.subscription_id AND item.establishment_id = establishment.id
             AND item.entitlement_code = sqlc.arg(access_right)::text
       )) AS paid_granted
FROM establishments AS establishment
LEFT JOIN establishment_trials AS trial ON trial.establishment_id = establishment.id
LEFT JOIN LATERAL (
    SELECT period.starts_at, period.ends_at, period.subscription_id
    FROM subscription_periods AS period
    WHERE period.establishment_id = establishment.id
      AND (sqlc.narg(paid_at)::timestamptz IS NULL
           OR tstzrange(period.starts_at, period.ends_at, '[)') @> sqlc.narg(paid_at)::timestamptz)
    ORDER BY period.ends_at DESC
    LIMIT 1
) AS paid ON true
WHERE establishment.id = sqlc.arg(establishment_id);
