-- +goose Up
ALTER TABLE appointment_state_changes
    ADD COLUMN client_id uuid,
    ALTER COLUMN block_id DROP NOT NULL,
    ALTER COLUMN changed_by DROP NOT NULL,
    ALTER COLUMN reason DROP NOT NULL,
    ADD CONSTRAINT appointment_state_changes_client_fk FOREIGN KEY (client_id, establishment_id)
        REFERENCES clients (id, establishment_id) ON DELETE RESTRICT,
    ADD CONSTRAINT appointment_state_changes_cancellation_actor CHECK (
        (client_id IS NULL AND block_id IS NOT NULL AND changed_by IS NOT NULL AND reason IS NOT NULL)
        OR (client_id IS NOT NULL AND block_id IS NULL AND changed_by IS NULL AND reason IS NULL
            AND previous_state = 'scheduled' AND new_state = 'canceled')
    );

CREATE INDEX appointment_state_changes_public_cancellation_idx
    ON appointment_state_changes (establishment_id, appointment_id, client_id)
    WHERE client_id IS NOT NULL;

-- +goose Down
LOCK TABLE appointment_state_changes IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM appointment_state_changes WHERE client_id IS NOT NULL) THEN
        RAISE EXCEPTION 'cannot roll back while public cancellation history exists';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP INDEX appointment_state_changes_public_cancellation_idx;
ALTER TABLE appointment_state_changes
    DROP CONSTRAINT appointment_state_changes_cancellation_actor,
    DROP CONSTRAINT appointment_state_changes_client_fk,
    DROP COLUMN client_id,
    ALTER COLUMN block_id SET NOT NULL,
    ALTER COLUMN changed_by SET NOT NULL,
    ALTER COLUMN reason SET NOT NULL;
