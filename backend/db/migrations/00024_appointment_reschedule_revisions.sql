-- +goose Up
ALTER TABLE appointments
    ADD COLUMN schedule_version bigint NOT NULL DEFAULT 0 CHECK (schedule_version >= 0),
    ADD CONSTRAINT appointments_client_identity UNIQUE (id, establishment_id, client_id);

CREATE TABLE appointment_reschedule_revisions (
    establishment_id uuid NOT NULL,
    appointment_id uuid NOT NULL,
    client_id uuid NOT NULL,
    changed_at timestamptz NOT NULL,
    operation_key uuid NOT NULL,
    request_digest bytea NOT NULL,
    previous_version bigint NOT NULL,
    new_version bigint NOT NULL,
    previous_starts_at timestamptz NOT NULL,
    previous_ends_at timestamptz NOT NULL,
    previous_service_id uuid NOT NULL,
    previous_professional_id uuid NOT NULL,
    previous_price_cents integer NOT NULL,
    previous_duration_minutes integer NOT NULL,
    new_starts_at timestamptz NOT NULL,
    new_ends_at timestamptz NOT NULL,
    new_service_id uuid NOT NULL,
    new_professional_id uuid NOT NULL,
    new_price_cents integer NOT NULL,
    new_duration_minutes integer NOT NULL,
    PRIMARY KEY (establishment_id, operation_key),
    UNIQUE (appointment_id, establishment_id, new_version),
    CHECK (previous_version >= 0 AND new_version = previous_version + 1),
    CHECK (previous_starts_at < previous_ends_at AND new_starts_at < new_ends_at),
    FOREIGN KEY (appointment_id, establishment_id, client_id)
        REFERENCES appointments (id, establishment_id, client_id) ON DELETE RESTRICT,
    FOREIGN KEY (previous_service_id, establishment_id)
        REFERENCES services (id, establishment_id) ON DELETE RESTRICT,
    FOREIGN KEY (new_service_id, establishment_id)
        REFERENCES services (id, establishment_id) ON DELETE RESTRICT,
    FOREIGN KEY (previous_professional_id, establishment_id)
        REFERENCES professionals (user_id, establishment_id) ON DELETE RESTRICT,
    FOREIGN KEY (new_professional_id, establishment_id)
        REFERENCES professionals (user_id, establishment_id) ON DELETE RESTRICT
);

-- +goose Down
LOCK TABLE appointments, appointment_reschedule_revisions IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM appointment_reschedule_revisions) THEN
        RAISE EXCEPTION 'cannot roll back while appointment reschedule revisions exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE appointment_reschedule_revisions;
ALTER TABLE appointments
    DROP CONSTRAINT appointments_client_identity,
    DROP COLUMN schedule_version;
