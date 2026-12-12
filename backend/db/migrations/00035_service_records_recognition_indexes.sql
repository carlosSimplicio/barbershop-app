-- +goose Up
-- The financial views filter by recognition date, for the whole establishment or for one professional.
CREATE INDEX service_records_recognition_idx
    ON service_records (establishment_id, completed_at, id);

CREATE INDEX service_records_professional_recognition_idx
    ON service_records (establishment_id, professional_id, completed_at, id);

-- +goose Down
DROP INDEX service_records_professional_recognition_idx;
DROP INDEX service_records_recognition_idx;
