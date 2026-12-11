-- +goose Up
-- A record without an appointment is a walk-in. Its own columns stay null on appointment records,
-- so the previous backend can keep completing appointments during a deploy.
ALTER TABLE service_records
    ALTER COLUMN appointment_id DROP NOT NULL,
    ADD COLUMN client_id uuid,
    ADD COLUMN service_price_cents integer,
    ADD COLUMN registered_at timestamptz,
    ADD COLUMN walk_in_version bigint,
    ADD CONSTRAINT service_records_tenant_identity UNIQUE (id, establishment_id),
    -- completed_at is the revenue recognition date, which for a walk-in is when the service happened.
    ADD CONSTRAINT service_records_origin_check CHECK (
        (appointment_id IS NOT NULL
            AND num_nonnulls(client_id, service_price_cents, registered_at, walk_in_version) = 0)
        OR (appointment_id IS NULL
            AND num_nonnulls(service_price_cents, registered_at, walk_in_version) = 3
            AND service_price_cents >= 0 AND walk_in_version >= 0
            AND completed_at = occurred_at AND occurred_at <= registered_at
            AND voided_schedule_version IS NULL)
    ),
    ADD CONSTRAINT service_records_client_fk
        FOREIGN KEY (client_id, establishment_id)
        REFERENCES clients (id, establishment_id) ON DELETE RESTRICT;

CREATE INDEX service_records_walk_in_agenda_idx
    ON service_records (establishment_id, occurred_at, id)
    WHERE appointment_id IS NULL;

-- The existing foreign key skips its check when appointment_id is null, so walk-in corrections need their own.
ALTER TABLE service_record_corrections
    ALTER COLUMN appointment_id DROP NOT NULL,
    ADD CONSTRAINT service_record_corrections_tenant_record_fk
        FOREIGN KEY (service_record_id, establishment_id)
        REFERENCES service_records (id, establishment_id) ON DELETE RESTRICT;

CREATE UNIQUE INDEX service_record_corrections_walk_in_version_idx
    ON service_record_corrections (establishment_id, service_record_id, previous_schedule_version)
    WHERE appointment_id IS NULL;

CREATE TABLE walk_in_creation_operations (
    establishment_id uuid NOT NULL,
    operation_key uuid NOT NULL,
    service_record_id uuid NOT NULL,
    request_digest bytea NOT NULL,
    PRIMARY KEY (establishment_id, operation_key),
    CONSTRAINT walk_in_creation_operations_record_fk
        FOREIGN KEY (service_record_id, establishment_id)
        REFERENCES service_records (id, establishment_id) ON DELETE RESTRICT
);

-- +goose Down
LOCK TABLE service_records, service_record_corrections, walk_in_creation_operations IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM service_records WHERE appointment_id IS NULL)
        OR EXISTS (SELECT 1 FROM service_record_corrections WHERE appointment_id IS NULL)
        OR EXISTS (SELECT 1 FROM walk_in_creation_operations) THEN
        RAISE EXCEPTION 'cannot roll back while walk-in service records exist';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP TABLE walk_in_creation_operations;
DROP INDEX service_record_corrections_walk_in_version_idx;
ALTER TABLE service_record_corrections
    DROP CONSTRAINT service_record_corrections_tenant_record_fk,
    ALTER COLUMN appointment_id SET NOT NULL;
DROP INDEX service_records_walk_in_agenda_idx;
ALTER TABLE service_records
    DROP CONSTRAINT service_records_client_fk,
    DROP CONSTRAINT service_records_origin_check,
    DROP CONSTRAINT service_records_tenant_identity,
    DROP COLUMN client_id,
    DROP COLUMN service_price_cents,
    DROP COLUMN registered_at,
    DROP COLUMN walk_in_version,
    ALTER COLUMN appointment_id SET NOT NULL;
