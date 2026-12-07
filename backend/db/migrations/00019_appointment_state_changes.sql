-- +goose Up
CREATE TABLE appointment_state_changes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL,
    appointment_id uuid NOT NULL,
    block_id uuid NOT NULL,
    changed_by uuid NOT NULL,
    changed_at timestamptz NOT NULL,
    reason text NOT NULL,
    previous_state text NOT NULL,
    new_state text NOT NULL,
    FOREIGN KEY (appointment_id, establishment_id)
        REFERENCES appointments (id, establishment_id) ON DELETE RESTRICT,
    FOREIGN KEY (block_id, establishment_id)
        REFERENCES professional_schedule_blocks (id, establishment_id) ON DELETE RESTRICT,
    FOREIGN KEY (changed_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT
);

-- +goose Down
LOCK TABLE appointment_state_changes IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM appointment_state_changes) THEN
        RAISE EXCEPTION 'cannot roll back appointment state changes while audit records exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE appointment_state_changes;
