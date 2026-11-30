-- +goose Up
CREATE INDEX professional_schedule_blocks_upcoming_by_end_idx
    ON professional_schedule_blocks (establishment_id, professional_id, ends_at)
    WHERE cancelled_at IS NULL;

-- +goose Down
DROP INDEX professional_schedule_blocks_upcoming_by_end_idx;
