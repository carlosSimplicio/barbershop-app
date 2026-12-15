-- +goose Up
CREATE TABLE subscriptions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL REFERENCES establishments (id) ON DELETE RESTRICT,
    created_by uuid NOT NULL,
    price_id uuid NOT NULL REFERENCES subscription_plan_prices (id) ON DELETE RESTRICT,
    interval_months integer NOT NULL CHECK (interval_months > 0),
    amount_cents bigint NOT NULL CHECK (amount_cents BETWEEN 1 AND 9007199254740991),
    currency text NOT NULL CHECK (currency = 'BRL'),
    created_at timestamptz NOT NULL,
    auto_renew boolean NOT NULL DEFAULT true,
    next_attempt_at timestamptz,
    closed_at timestamptz,
    close_reason text,
    UNIQUE (id, establishment_id),
    CONSTRAINT subscriptions_owner_tenant_fk FOREIGN KEY (created_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT subscriptions_close_check CHECK (
        (closed_at IS NULL AND close_reason IS NULL) OR
        (closed_at IS NOT NULL AND closed_at >= created_at AND close_reason IS NOT NULL
            AND close_reason IN ('expired', 'declined') AND NOT auto_renew)
    ),
    CONSTRAINT subscriptions_next_attempt_check CHECK (
        next_attempt_at IS NULL OR (auto_renew AND next_attempt_at > created_at)
    )
);

CREATE UNIQUE INDEX subscriptions_open_establishment_idx
    ON subscriptions (establishment_id) WHERE closed_at IS NULL;
CREATE INDEX subscriptions_history_idx ON subscriptions (establishment_id, created_at DESC, id DESC);
CREATE INDEX subscriptions_renewal_due_idx ON subscriptions (next_attempt_at, id)
    WHERE auto_renew AND closed_at IS NULL AND next_attempt_at IS NOT NULL;

CREATE TABLE subscription_operations (
    id uuid PRIMARY KEY,
    subscription_id uuid NOT NULL,
    establishment_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('initial', 'renewal')),
    previous_period_id uuid,
    created_by uuid,
    created_at timestamptz NOT NULL,
    UNIQUE (id, subscription_id, establishment_id),
    CONSTRAINT subscription_operations_actor_check CHECK (
        (kind = 'initial' AND created_by IS NOT NULL AND previous_period_id IS NULL) OR
        (kind = 'renewal' AND created_by IS NULL AND previous_period_id IS NOT NULL)
    ),
    CONSTRAINT subscription_operations_tenant_fk FOREIGN KEY (subscription_id, establishment_id)
        REFERENCES subscriptions (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT subscription_operations_actor_tenant_fk FOREIGN KEY (created_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX subscription_operations_initial_idx
    ON subscription_operations (subscription_id) WHERE kind = 'initial';
CREATE UNIQUE INDEX subscription_operations_renewal_idx
    ON subscription_operations (previous_period_id) WHERE previous_period_id IS NOT NULL;

CREATE TABLE subscription_periods (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id uuid NOT NULL,
    establishment_id uuid NOT NULL,
    operation_id uuid NOT NULL UNIQUE,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    UNIQUE (id, subscription_id, establishment_id),
    CHECK (starts_at < ends_at),
    CONSTRAINT subscription_periods_operation_tenant_fk FOREIGN KEY (operation_id, subscription_id, establishment_id)
        REFERENCES subscription_operations (id, subscription_id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT subscription_periods_overlap EXCLUDE USING gist (
        establishment_id WITH =, tstzrange(starts_at, ends_at, '[)') WITH &&
    )
);

CREATE INDEX subscription_periods_latest_idx ON subscription_periods (subscription_id, ends_at DESC);

ALTER TABLE subscription_operations
    ADD CONSTRAINT subscription_operations_previous_period_fk
    FOREIGN KEY (previous_period_id, subscription_id, establishment_id)
    REFERENCES subscription_periods (id, subscription_id, establishment_id) ON DELETE RESTRICT;

CREATE TABLE subscription_charge_attempts (
    operation_id uuid NOT NULL,
    subscription_id uuid NOT NULL,
    establishment_id uuid NOT NULL,
    attempt_number integer NOT NULL CHECK (attempt_number > 0),
    decision text NOT NULL CHECK (decision IN ('approved', 'retry', 'declined')),
    decided_at timestamptz NOT NULL,
    PRIMARY KEY (operation_id, attempt_number),
    CONSTRAINT subscription_charge_attempts_operation_tenant_fk FOREIGN KEY (operation_id, subscription_id, establishment_id)
        REFERENCES subscription_operations (id, subscription_id, establishment_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX subscription_charge_attempts_terminal_idx
    ON subscription_charge_attempts (operation_id) WHERE decision IN ('approved', 'declined');

CREATE TABLE subscription_auto_renewal_changes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id uuid NOT NULL,
    establishment_id uuid NOT NULL,
    period_id uuid NOT NULL,
    changed_by uuid NOT NULL,
    auto_renew boolean NOT NULL,
    changed_at timestamptz NOT NULL,
    CONSTRAINT subscription_auto_renewal_changes_period_fk FOREIGN KEY (period_id, subscription_id, establishment_id)
        REFERENCES subscription_periods (id, subscription_id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT subscription_auto_renewal_changes_actor_fk FOREIGN KEY (changed_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT
);

CREATE TABLE subscription_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id uuid NOT NULL,
    establishment_id uuid NOT NULL,
    entitlement_code text NOT NULL CHECK (btrim(entitlement_code) <> ''),
    amount_cents bigint NOT NULL CHECK (amount_cents BETWEEN 0 AND 9007199254740991),
    currency text NOT NULL CHECK (currency = 'BRL'),
    UNIQUE (subscription_id, entitlement_code),
    CONSTRAINT subscription_items_tenant_fk FOREIGN KEY (subscription_id, establishment_id)
        REFERENCES subscriptions (id, establishment_id) ON DELETE RESTRICT
);

-- +goose Down
LOCK TABLE subscriptions, subscription_operations, subscription_periods,
    subscription_charge_attempts, subscription_auto_renewal_changes, subscription_items IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM subscriptions) THEN
        RAISE EXCEPTION 'cannot roll back subscription history while contracts exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE subscription_items;
DROP TABLE subscription_auto_renewal_changes;
DROP TABLE subscription_charge_attempts;
ALTER TABLE subscription_operations DROP CONSTRAINT subscription_operations_previous_period_fk;
DROP TABLE subscription_periods;
DROP TABLE subscription_operations;
DROP TABLE subscriptions;
