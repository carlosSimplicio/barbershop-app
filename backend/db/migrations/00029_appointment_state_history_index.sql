-- +goose Up
CREATE INDEX appointment_state_changes_history_idx
    ON appointment_state_changes (establishment_id, appointment_id, changed_at DESC, id DESC);

-- +goose Down
DROP INDEX appointment_state_changes_history_idx;
