-- +goose Up
CREATE INDEX professional_schedule_blocks_cancelled_by_time_idx
    ON professional_schedule_blocks (establishment_id, professional_id, cancelled_at DESC, id DESC)
    WHERE cancelled_at IS NOT NULL;

CREATE INDEX professional_schedule_blocks_uncancelled_by_end_idx
    ON professional_schedule_blocks (establishment_id, professional_id, ends_at DESC, id DESC)
    WHERE cancelled_at IS NULL;

DROP INDEX professional_schedule_blocks_history_idx;
DROP INDEX professional_schedule_blocks_upcoming_by_end_idx;

-- +goose Down
CREATE INDEX professional_schedule_blocks_history_idx
    ON professional_schedule_blocks (establishment_id, professional_id, (COALESCE(cancelled_at, ends_at)) DESC, id DESC);

CREATE INDEX professional_schedule_blocks_upcoming_by_end_idx
    ON professional_schedule_blocks (establishment_id, professional_id, ends_at)
    WHERE cancelled_at IS NULL;

DROP INDEX professional_schedule_blocks_cancelled_by_time_idx;
DROP INDEX professional_schedule_blocks_uncancelled_by_end_idx;
