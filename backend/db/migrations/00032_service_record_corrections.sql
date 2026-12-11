-- +goose Up
ALTER TABLE service_records
    ADD COLUMN voided_at timestamptz,
    ADD COLUMN voided_by uuid,
    ADD COLUMN void_reason text,
    DROP CONSTRAINT service_records_appointment_key,
    ADD CONSTRAINT service_records_appointment_identity UNIQUE (id, establishment_id, appointment_id),
    ADD CONSTRAINT service_records_void_check CHECK (
        num_nonnulls(voided_at, voided_by, void_reason) IN (0, 3)
    ),
    ADD CONSTRAINT service_records_voided_by_fk
        FOREIGN KEY (voided_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT;

-- A voided record stays in the audit trail, so only the current record is unique.
CREATE UNIQUE INDEX service_records_current_appointment_idx
    ON service_records (establishment_id, appointment_id)
    WHERE voided_at IS NULL;

CREATE INDEX service_records_appointment_history_idx
    ON service_records (establishment_id, appointment_id, completed_at DESC, id DESC);

CREATE TABLE service_record_corrections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL,
    service_record_id uuid NOT NULL,
    appointment_id uuid NOT NULL,
    corrected_by uuid NOT NULL,
    corrected_at timestamptz NOT NULL,
    reason text NOT NULL,
    previous_schedule_version bigint NOT NULL,
    new_schedule_version bigint NOT NULL,
    previous_charged_amount_cents integer NOT NULL,
    previous_payment_method text,
    previous_commission_amount_cents integer NOT NULL,
    new_charged_amount_cents integer NOT NULL,
    new_payment_method text,
    new_commission_amount_cents integer NOT NULL,
    CONSTRAINT service_record_corrections_version_key
        UNIQUE (establishment_id, appointment_id, previous_schedule_version),
    CONSTRAINT service_record_corrections_version_check CHECK (
        previous_schedule_version >= 0 AND new_schedule_version = previous_schedule_version + 1
    ),
    CONSTRAINT service_record_corrections_previous_payment_check CHECK (
        (previous_charged_amount_cents = 0 AND previous_payment_method IS NULL)
        OR (previous_charged_amount_cents > 0 AND previous_payment_method IS NOT NULL
            AND previous_payment_method IN ('pix', 'card', 'cash'))
    ),
    CONSTRAINT service_record_corrections_new_payment_check CHECK (
        (new_charged_amount_cents = 0 AND new_payment_method IS NULL)
        OR (new_charged_amount_cents > 0 AND new_payment_method IS NOT NULL
            AND new_payment_method IN ('pix', 'card', 'cash'))
    ),
    CONSTRAINT service_record_corrections_commission_check CHECK (
        previous_commission_amount_cents BETWEEN 0 AND previous_charged_amount_cents
        AND new_commission_amount_cents BETWEEN 0 AND new_charged_amount_cents
    ),
    CONSTRAINT service_record_corrections_record_fk
        FOREIGN KEY (service_record_id, establishment_id, appointment_id)
        REFERENCES service_records (id, establishment_id, appointment_id) ON DELETE RESTRICT,
    CONSTRAINT service_record_corrections_corrected_by_fk
        FOREIGN KEY (corrected_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT
);

ALTER TABLE appointment_state_changes
    DROP CONSTRAINT appointment_state_changes_actor,
    ADD CONSTRAINT appointment_state_changes_actor CHECK (
        (client_id IS NULL AND block_id IS NOT NULL AND changed_by IS NOT NULL AND reason IS NOT NULL
            AND previous_schedule_version IS NULL AND new_schedule_version IS NULL
            AND previous_state <> 'completed' AND new_state <> 'completed')
        OR (client_id IS NOT NULL AND block_id IS NULL AND changed_by IS NULL AND reason IS NULL
            AND previous_state = 'scheduled' AND new_state = 'canceled'
            AND previous_schedule_version IS NULL AND new_schedule_version IS NULL)
        OR (client_id IS NULL AND block_id IS NULL AND changed_by IS NOT NULL
            AND previous_schedule_version IS NOT NULL AND new_schedule_version IS NOT NULL
            AND previous_schedule_version >= 0 AND new_schedule_version = previous_schedule_version + 1
            AND (
                (previous_state IN ('scheduled', 'canceled', 'no_show')
                    AND new_state IN ('scheduled', 'canceled', 'no_show') AND previous_state <> new_state
                    AND (reason IS NOT NULL OR (previous_state = 'scheduled' AND new_state = 'no_show')))
                OR (previous_state = 'scheduled' AND new_state = 'completed' AND reason IS NULL)
                OR (previous_state IN ('canceled', 'no_show') AND new_state = 'completed' AND reason IS NOT NULL)
                OR (previous_state = 'completed' AND new_state IN ('canceled', 'no_show') AND reason IS NOT NULL)
            ))
    );

-- +goose Down
LOCK TABLE appointments, appointment_state_changes, service_records, service_record_corrections IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM service_record_corrections)
        OR EXISTS (SELECT 1 FROM service_records WHERE voided_at IS NOT NULL)
        OR EXISTS (
            SELECT 1 FROM appointment_state_changes
            WHERE previous_state = 'completed' OR (new_state = 'completed' AND previous_state <> 'scheduled')
        ) THEN
        RAISE EXCEPTION 'cannot roll back while service record corrections or voids exist';
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE appointment_state_changes
    DROP CONSTRAINT appointment_state_changes_actor,
    ADD CONSTRAINT appointment_state_changes_actor CHECK (
        (client_id IS NULL AND block_id IS NOT NULL AND changed_by IS NOT NULL AND reason IS NOT NULL
            AND previous_schedule_version IS NULL AND new_schedule_version IS NULL
            AND previous_state <> 'completed' AND new_state <> 'completed')
        OR (client_id IS NOT NULL AND block_id IS NULL AND changed_by IS NULL AND reason IS NULL
            AND previous_state = 'scheduled' AND new_state = 'canceled'
            AND previous_schedule_version IS NULL AND new_schedule_version IS NULL)
        OR (client_id IS NULL AND block_id IS NULL AND changed_by IS NOT NULL
            AND previous_schedule_version IS NOT NULL AND new_schedule_version IS NOT NULL
            AND previous_schedule_version >= 0 AND new_schedule_version = previous_schedule_version + 1
            AND (
                (previous_state IN ('scheduled', 'canceled', 'no_show')
                    AND new_state IN ('scheduled', 'canceled', 'no_show') AND previous_state <> new_state
                    AND (reason IS NOT NULL OR (previous_state = 'scheduled' AND new_state = 'no_show')))
                OR (previous_state = 'scheduled' AND new_state = 'completed' AND reason IS NULL)
            ))
    );

DROP TABLE service_record_corrections;
DROP INDEX service_records_appointment_history_idx;
DROP INDEX service_records_current_appointment_idx;
ALTER TABLE service_records
    DROP CONSTRAINT service_records_voided_by_fk,
    DROP CONSTRAINT service_records_void_check,
    DROP CONSTRAINT service_records_appointment_identity,
    ADD CONSTRAINT service_records_appointment_key UNIQUE (establishment_id, appointment_id),
    DROP COLUMN voided_at,
    DROP COLUMN voided_by,
    DROP COLUMN void_reason;
