-- +goose Up
ALTER TABLE service_records
    ADD COLUMN voided_schedule_version bigint,
    ADD CONSTRAINT service_records_void_version_check CHECK (
        voided_schedule_version IS NULL OR (voided_at IS NOT NULL AND voided_schedule_version > 0)
    );

CREATE UNIQUE INDEX service_records_void_version_idx
    ON service_records (establishment_id, appointment_id, voided_schedule_version)
    WHERE voided_schedule_version IS NOT NULL;

-- +goose Down
LOCK TABLE service_records IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM service_records WHERE voided_schedule_version IS NOT NULL) THEN
        RAISE EXCEPTION 'cannot roll back while service record void versions exist';
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE service_records DROP COLUMN voided_schedule_version;
