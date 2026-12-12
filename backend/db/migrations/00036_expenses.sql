-- +goose Up
-- Default categories belong to the platform, so no establishment can rename or remove them.
CREATE TABLE expense_default_categories (
    code text PRIMARY KEY,
    name text NOT NULL,
    position smallint NOT NULL UNIQUE
);

INSERT INTO expense_default_categories (code, name, position) VALUES
    ('rent', 'Aluguel', 1),
    ('water', 'Água', 2),
    ('electricity', 'Energia', 3),
    ('internet_phone', 'Internet/telefone', 4),
    ('supplies', 'Materiais e insumos', 5),
    ('maintenance', 'Manutenção', 6),
    ('marketing', 'Marketing', 7),
    ('taxes_fees', 'Impostos e taxas', 8),
    ('other', 'Outros', 9)
ON CONFLICT (code) DO NOTHING;

CREATE TABLE expense_categories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL REFERENCES establishments (id) ON DELETE RESTRICT,
    name text NOT NULL,
    -- The application folds the case of the name, so uniqueness does not depend on the database locale.
    name_key text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT expense_categories_tenant_identity UNIQUE (id, establishment_id),
    CONSTRAINT expense_categories_name_key UNIQUE (establishment_id, name_key)
);

CREATE TABLE expenses (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL REFERENCES establishments (id) ON DELETE RESTRICT,
    description text NOT NULL,
    default_category_code text REFERENCES expense_default_categories (code) ON DELETE RESTRICT,
    category_id uuid,
    amount_cents integer NOT NULL,
    planned_date date NOT NULL,
    paid_date date,
    status text NOT NULL,
    version bigint NOT NULL DEFAULT 0,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    canceled_at timestamptz,
    canceled_by uuid,
    cancellation_reason text,
    CONSTRAINT expenses_tenant_identity UNIQUE (id, establishment_id),
    CONSTRAINT expenses_category_check CHECK (num_nonnulls(default_category_code, category_id) = 1),
    CONSTRAINT expenses_amount_check CHECK (amount_cents > 0),
    CONSTRAINT expenses_version_check CHECK (version >= 0),
    -- A canceled expense keeps the payment date it had.
    CONSTRAINT expenses_status_check CHECK (
        (status = 'planned' AND paid_date IS NULL)
        OR (status = 'paid' AND paid_date IS NOT NULL)
        OR status = 'canceled'
    ),
    CONSTRAINT expenses_cancellation_check CHECK (
        num_nonnulls(canceled_at, canceled_by, cancellation_reason) = CASE WHEN status = 'canceled' THEN 3 ELSE 0 END
    ),
    CONSTRAINT expenses_category_fk
        FOREIGN KEY (category_id, establishment_id)
        REFERENCES expense_categories (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT expenses_created_by_fk
        FOREIGN KEY (created_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT expenses_canceled_by_fk
        FOREIGN KEY (canceled_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT
);

CREATE INDEX expenses_planned_idx
    ON expenses (establishment_id, planned_date, id)
    WHERE status = 'planned';

CREATE INDEX expenses_paid_idx
    ON expenses (establishment_id, paid_date DESC, id DESC)
    WHERE status = 'paid';

CREATE INDEX expenses_canceled_idx
    ON expenses (establishment_id, canceled_at DESC, id DESC)
    WHERE status = 'canceled';

CREATE TABLE expense_changes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL,
    expense_id uuid NOT NULL,
    kind text NOT NULL,
    changed_by uuid NOT NULL,
    changed_at timestamptz NOT NULL,
    reason text,
    previous_version bigint,
    new_version bigint NOT NULL,
    previous_description text,
    previous_default_category_code text REFERENCES expense_default_categories (code) ON DELETE RESTRICT,
    previous_category_id uuid,
    previous_amount_cents integer,
    previous_planned_date date,
    previous_paid_date date,
    previous_status text,
    new_description text NOT NULL,
    new_default_category_code text REFERENCES expense_default_categories (code) ON DELETE RESTRICT,
    new_category_id uuid,
    new_amount_cents integer NOT NULL,
    new_planned_date date NOT NULL,
    new_paid_date date,
    new_status text NOT NULL,
    -- Versions advance by one, so each previous version originates at most one change.
    CONSTRAINT expense_changes_version_key UNIQUE (establishment_id, expense_id, new_version),
    CONSTRAINT expense_changes_previous_values_check CHECK (
        (kind = 'created'
            AND new_version = 0
            AND num_nonnulls(previous_version, previous_description, previous_default_category_code, previous_category_id,
                previous_amount_cents, previous_planned_date, previous_paid_date, previous_status) = 0)
        OR (kind <> 'created'
            AND num_nonnulls(previous_version, previous_description, previous_amount_cents, previous_planned_date, previous_status) = 5
            AND num_nonnulls(previous_default_category_code, previous_category_id) = 1
            AND previous_version >= 0 AND new_version = previous_version + 1)
    ),
    CONSTRAINT expense_changes_new_category_check CHECK (num_nonnulls(new_default_category_code, new_category_id) = 1),
    CONSTRAINT expense_changes_transition_check CHECK (
        (kind = 'created' AND new_status IN ('planned', 'paid') AND reason IS NULL)
        OR (kind <> 'created' AND previous_status IS NOT NULL AND (
            (kind = 'edited' AND previous_status IN ('planned', 'paid') AND new_status = previous_status AND reason IS NULL)
            OR (kind = 'paid' AND previous_status = 'planned' AND new_status = 'paid' AND reason IS NULL)
            OR (kind = 'payment_reverted' AND previous_status = 'paid' AND new_status = 'planned' AND reason IS NOT NULL)
            OR (kind = 'canceled' AND previous_status IN ('planned', 'paid') AND new_status = 'canceled' AND reason IS NOT NULL)
        ))
    ),
    CONSTRAINT expense_changes_paid_date_check CHECK (
        (previous_status IS NULL OR (previous_status = 'paid') = (previous_paid_date IS NOT NULL))
        AND (new_status = 'canceled' OR (new_status = 'paid') = (new_paid_date IS NOT NULL))
    ),
    CONSTRAINT expense_changes_expense_fk
        FOREIGN KEY (expense_id, establishment_id)
        REFERENCES expenses (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT expense_changes_changed_by_fk
        FOREIGN KEY (changed_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT expense_changes_previous_category_fk
        FOREIGN KEY (previous_category_id, establishment_id)
        REFERENCES expense_categories (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT expense_changes_new_category_fk
        FOREIGN KEY (new_category_id, establishment_id)
        REFERENCES expense_categories (id, establishment_id) ON DELETE RESTRICT
);

CREATE TABLE expense_creation_operations (
    establishment_id uuid NOT NULL,
    operation_key uuid NOT NULL,
    expense_id uuid NOT NULL,
    request_digest bytea NOT NULL,
    PRIMARY KEY (establishment_id, operation_key),
    CONSTRAINT expense_creation_operations_expense_fk
        FOREIGN KEY (expense_id, establishment_id)
        REFERENCES expenses (id, establishment_id) ON DELETE RESTRICT
);

-- +goose Down
-- History and operations only exist with an expense, so checking expenses protects them too.
LOCK TABLE expense_categories, expenses, expense_changes, expense_creation_operations IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM expenses)
        OR EXISTS (SELECT 1 FROM expense_categories) THEN
        RAISE EXCEPTION 'cannot roll back while expenses or custom categories exist';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP TABLE expense_creation_operations;
DROP TABLE expense_changes;
DROP TABLE expenses;
DROP TABLE expense_categories;
DROP TABLE expense_default_categories;
