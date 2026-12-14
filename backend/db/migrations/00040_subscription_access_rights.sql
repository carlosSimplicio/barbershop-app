-- +goose Up
CREATE TABLE subscription_plan_rights (
    plan_id uuid NOT NULL REFERENCES subscription_plans (id) ON DELETE RESTRICT,
    code text NOT NULL CHECK (btrim(code) <> ''),
    PRIMARY KEY (plan_id, code)
);

INSERT INTO subscription_plan_rights (plan_id, code)
SELECT plan.id, right_code.code
FROM subscription_plans AS plan
CROSS JOIN (VALUES ('write'), ('public_schedule')) AS right_code(code)
WHERE plan.code = 'complete'
ON CONFLICT DO NOTHING;

CREATE INDEX subscription_periods_establishment_latest_idx ON subscription_periods (establishment_id, ends_at DESC);

-- +goose Down
DROP INDEX subscription_periods_establishment_latest_idx;
DROP TABLE subscription_plan_rights;
