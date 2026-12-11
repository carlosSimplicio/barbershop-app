-- +goose Up
ALTER TABLE professionals
    ADD COLUMN commission_rate_basis_points integer DEFAULT 0,
    ADD COLUMN commission_amount_cents bigint,
    ADD CONSTRAINT professionals_commission_rule_check CHECK (
        num_nonnulls(commission_rate_basis_points, commission_amount_cents) = 1
    );

ALTER TABLE professional_services
    ADD COLUMN commission_rate_basis_points integer,
    ADD COLUMN commission_amount_cents bigint,
    ADD CONSTRAINT professional_services_commission_rule_check CHECK (
        num_nonnulls(commission_rate_basis_points, commission_amount_cents) <= 1
    );

-- +goose Down
LOCK TABLE professionals, professional_services IN ACCESS EXCLUSIVE MODE;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM professionals
        WHERE commission_rate_basis_points IS DISTINCT FROM 0 OR commission_amount_cents IS NOT NULL
    ) OR EXISTS (
        SELECT 1 FROM professional_services
        WHERE commission_rate_basis_points IS NOT NULL OR commission_amount_cents IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'cannot roll back while commission configurations exist';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE professional_services
    DROP CONSTRAINT professional_services_commission_rule_check,
    DROP COLUMN commission_amount_cents,
    DROP COLUMN commission_rate_basis_points;

ALTER TABLE professionals
    DROP CONSTRAINT professionals_commission_rule_check,
    DROP COLUMN commission_amount_cents,
    DROP COLUMN commission_rate_basis_points;
