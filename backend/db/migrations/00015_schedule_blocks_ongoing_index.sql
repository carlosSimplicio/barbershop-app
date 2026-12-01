-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE INDEX professional_schedule_blocks_ongoing_idx
    ON professional_schedule_blocks USING gist (
        establishment_id, professional_id, tstzrange(starts_at, ends_at, '[)')
    )
    WHERE cancelled_at IS NULL;

-- +goose Down
DROP INDEX professional_schedule_blocks_ongoing_idx;
