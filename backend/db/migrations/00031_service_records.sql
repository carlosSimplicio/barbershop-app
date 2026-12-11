-- +goose Up
CREATE TABLE service_records (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL,
    appointment_id uuid NOT NULL,
    professional_id uuid NOT NULL,
    service_id uuid NOT NULL,
    charged_amount_cents integer NOT NULL,
    payment_method text,
    commission_rate_basis_points integer,
    commission_rule_amount_cents bigint,
    commission_amount_cents integer NOT NULL,
    occurred_at timestamptz NOT NULL,
    completed_at timestamptz NOT NULL,
    completed_by uuid NOT NULL,
    CONSTRAINT service_records_appointment_key UNIQUE (establishment_id, appointment_id),
    CONSTRAINT service_records_payment_check CHECK (
        (charged_amount_cents = 0 AND payment_method IS NULL)
        OR (charged_amount_cents > 0 AND payment_method IS NOT NULL AND payment_method IN ('pix', 'card', 'cash'))
    ),
    CONSTRAINT service_records_commission_rule_check CHECK (
        num_nonnulls(commission_rate_basis_points, commission_rule_amount_cents) = 1
    ),
    CONSTRAINT service_records_commission_amount_check CHECK (
        commission_amount_cents BETWEEN 0 AND charged_amount_cents
    ),
    CONSTRAINT service_records_appointment_fk
        FOREIGN KEY (appointment_id, establishment_id)
        REFERENCES appointments (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT service_records_professional_fk
        FOREIGN KEY (professional_id, establishment_id)
        REFERENCES professionals (user_id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT service_records_service_fk
        FOREIGN KEY (service_id, establishment_id)
        REFERENCES services (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT service_records_completed_by_fk
        FOREIGN KEY (completed_by, establishment_id)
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
            ))
    );

-- +goose Down
LOCK TABLE appointments, appointment_state_changes, service_records IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM service_records)
        OR EXISTS (SELECT 1 FROM appointment_state_changes WHERE new_state = 'completed') THEN
        RAISE EXCEPTION 'cannot roll back while service records or completed appointments exist';
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE appointment_state_changes
    DROP CONSTRAINT appointment_state_changes_actor,
    ADD CONSTRAINT appointment_state_changes_actor CHECK (
        (client_id IS NULL AND block_id IS NOT NULL AND changed_by IS NOT NULL AND reason IS NOT NULL
            AND previous_schedule_version IS NULL AND new_schedule_version IS NULL)
        OR (client_id IS NOT NULL AND block_id IS NULL AND changed_by IS NULL AND reason IS NULL
            AND previous_state = 'scheduled' AND new_state = 'canceled'
            AND previous_schedule_version IS NULL AND new_schedule_version IS NULL)
        OR (client_id IS NULL AND block_id IS NULL AND changed_by IS NOT NULL
            AND previous_schedule_version IS NOT NULL AND new_schedule_version IS NOT NULL
            AND previous_schedule_version >= 0 AND new_schedule_version = previous_schedule_version + 1
            AND previous_state IN ('scheduled', 'canceled', 'no_show')
            AND new_state IN ('scheduled', 'canceled', 'no_show') AND previous_state <> new_state
            AND (reason IS NOT NULL OR (previous_state = 'scheduled' AND new_state = 'no_show')))
    );

DROP TABLE service_records;
