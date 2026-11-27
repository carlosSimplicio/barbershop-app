-- +goose Up
CREATE TABLE professional_schedule_blocks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL,
    professional_id uuid NOT NULL,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    reason text,
    operation_key uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid NOT NULL,
    cancelled_at timestamptz,
    cancelled_by uuid,
    UNIQUE (id, establishment_id),
    UNIQUE (establishment_id, professional_id, created_by, operation_key),
    CHECK (starts_at < ends_at),
    CHECK ((cancelled_at IS NULL) = (cancelled_by IS NULL)),
    CONSTRAINT professional_schedule_blocks_professional_fk
        FOREIGN KEY (professional_id, establishment_id)
        REFERENCES professionals (user_id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT professional_schedule_blocks_created_by_fk
        FOREIGN KEY (created_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT professional_schedule_blocks_cancelled_by_fk
        FOREIGN KEY (cancelled_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT
);

CREATE INDEX professional_schedule_blocks_upcoming_idx
    ON professional_schedule_blocks (establishment_id, professional_id, starts_at, id)
    WHERE cancelled_at IS NULL;

CREATE INDEX professional_schedule_blocks_history_idx
    ON professional_schedule_blocks (establishment_id, professional_id, (COALESCE(cancelled_at, ends_at)) DESC, id DESC);

CREATE TABLE professional_schedule_block_revisions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL,
    block_id uuid NOT NULL,
    changed_by uuid NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now(),
    previous_starts_at timestamptz NOT NULL,
    previous_ends_at timestamptz NOT NULL,
    previous_reason text,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    reason text,
    CHECK (previous_starts_at < previous_ends_at),
    CHECK (starts_at < ends_at),
    CONSTRAINT professional_schedule_block_revisions_block_fk
        FOREIGN KEY (block_id, establishment_id)
        REFERENCES professional_schedule_blocks (id, establishment_id) ON DELETE RESTRICT,
    CONSTRAINT professional_schedule_block_revisions_changed_by_fk
        FOREIGN KEY (changed_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT
);

CREATE INDEX professional_schedule_block_revisions_block_idx
    ON professional_schedule_block_revisions (establishment_id, block_id, changed_at, id);

-- +goose Down
-- Hold both tables until commit so no records can appear after the emptiness check.
LOCK TABLE professional_schedule_blocks, professional_schedule_block_revisions IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM professional_schedule_blocks)
        OR EXISTS (SELECT 1 FROM professional_schedule_block_revisions) THEN
        RAISE EXCEPTION 'cannot roll back professional schedule blocks while blocks or revisions exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE professional_schedule_block_revisions;
DROP TABLE professional_schedule_blocks;
