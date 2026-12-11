-- +goose Up
CREATE INDEX appointments_operational_agenda_idx
    ON appointments (establishment_id, starts_at, id);

-- +goose Down
DROP INDEX appointments_operational_agenda_idx;
