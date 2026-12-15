-- +goose Up
CREATE TABLE subscription_plans (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    CONSTRAINT subscription_plans_name_check CHECK (length(btrim(name)) > 0)
);

CREATE TABLE subscription_plan_options (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    plan_id uuid NOT NULL REFERENCES subscription_plans (id) ON DELETE RESTRICT,
    interval_months integer NOT NULL CHECK (interval_months > 0),
    UNIQUE (plan_id, interval_months)
);

CREATE TABLE subscription_plan_prices (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    option_id uuid NOT NULL REFERENCES subscription_plan_options (id) ON DELETE RESTRICT,
    version integer NOT NULL CHECK (version > 0),
    currency text NOT NULL CHECK (currency = 'BRL'),
    amount_cents bigint NOT NULL CHECK (amount_cents BETWEEN 1 AND 9007199254740991),
    current boolean NOT NULL,
    UNIQUE (option_id, version)
);

CREATE UNIQUE INDEX subscription_plan_current_price_idx
    ON subscription_plan_prices (option_id) WHERE current;

INSERT INTO subscription_plans (id, code, name)
VALUES ('4424b59d-d32e-4584-80d0-195f8e6e6a7d', 'complete', 'Plano completo')
ON CONFLICT (code) DO NOTHING;

INSERT INTO subscription_plan_options (id, plan_id, interval_months)
SELECT seed.id, plan.id, seed.interval_months
FROM subscription_plans AS plan
CROSS JOIN (VALUES
    ('4314f064-7fc1-4126-9da5-653f9730f038'::uuid, 1),
    ('62ee1493-988a-44ae-b466-49a9da6657f0'::uuid, 12)
) AS seed(id, interval_months)
WHERE plan.code = 'complete'
ON CONFLICT (plan_id, interval_months) DO NOTHING;

INSERT INTO subscription_plan_prices (id, option_id, version, currency, amount_cents, current)
SELECT seed.id, option.id, 1, 'BRL', seed.amount_cents, true
FROM subscription_plan_options AS option
JOIN subscription_plans AS plan ON plan.id = option.plan_id
JOIN (VALUES
    ('db39e571-1428-4847-84a7-bbe11609a11d'::uuid, 1, 2000),
    ('60ebc91d-27f9-4e91-8901-c5871a996ecf'::uuid, 12, 20000)
) AS seed(id, interval_months, amount_cents) ON seed.interval_months = option.interval_months
WHERE plan.code = 'complete'
ON CONFLICT (option_id, version) DO NOTHING;

-- +goose Down
DROP TABLE subscription_plan_prices;
DROP TABLE subscription_plan_options;
DROP TABLE subscription_plans;
