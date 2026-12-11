-- +goose Up
ALTER TABLE appointment_state_changes
    ADD COLUMN previous_schedule_version bigint,
    ADD COLUMN new_schedule_version bigint,
    DROP CONSTRAINT appointment_state_changes_cancellation_actor,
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

CREATE UNIQUE INDEX appointment_state_changes_staff_version_idx
    ON appointment_state_changes (establishment_id, appointment_id, previous_schedule_version)
    WHERE previous_schedule_version IS NOT NULL;

-- +goose Down
LOCK TABLE appointment_state_changes IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM appointment_state_changes WHERE previous_schedule_version IS NOT NULL) THEN
        RAISE EXCEPTION 'cannot roll back while staff appointment state changes exist';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP INDEX appointment_state_changes_staff_version_idx;
ALTER TABLE appointment_state_changes
    DROP CONSTRAINT appointment_state_changes_actor,
    DROP COLUMN previous_schedule_version,
    DROP COLUMN new_schedule_version,
    ADD CONSTRAINT appointment_state_changes_cancellation_actor CHECK (
        (client_id IS NULL AND block_id IS NOT NULL AND changed_by IS NOT NULL AND reason IS NOT NULL)
        OR (client_id IS NOT NULL AND block_id IS NULL AND changed_by IS NULL AND reason IS NULL
            AND previous_state = 'scheduled' AND new_state = 'canceled')
    );
