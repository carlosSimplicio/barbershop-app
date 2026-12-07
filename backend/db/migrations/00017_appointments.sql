-- +goose Up
CREATE TABLE appointments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL,
    client_id uuid NOT NULL,
    service_id uuid NOT NULL,
    professional_id uuid NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    price_cents integer NOT NULL,
    duration_minutes integer NOT NULL,
    state text NOT NULL DEFAULT 'scheduled',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, establishment_id),
    CHECK (starts_at < ends_at),
    CHECK (state IN ('scheduled', 'completed', 'canceled', 'no_show')),
    CONSTRAINT appointments_client_fk
        FOREIGN KEY (client_id, establishment_id)
        REFERENCES clients (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT appointments_service_fk
        FOREIGN KEY (service_id, establishment_id)
        REFERENCES services (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT appointments_professional_fk
        FOREIGN KEY (professional_id, establishment_id)
        REFERENCES professionals (user_id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT appointments_scheduled_occupation EXCLUDE USING gist (
        establishment_id WITH =,
        professional_id WITH =,
        tstzrange(starts_at, ends_at, '[)') WITH &&
    ) WHERE (state = 'scheduled')
);

-- +goose Down
LOCK TABLE appointments IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM appointments) THEN
        RAISE EXCEPTION 'cannot roll back appointments while appointment records exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE appointments;
