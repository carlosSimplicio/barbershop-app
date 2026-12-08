-- +goose Up
CREATE INDEX appointments_scheduled_lookup_idx
    ON appointments (establishment_id, client_id, starts_at, id)
    WHERE state = 'scheduled';

-- +goose Down
DROP INDEX appointments_scheduled_lookup_idx;
