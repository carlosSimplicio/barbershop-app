-- +goose Up
ALTER TABLE professional_schedule_blocks ADD COLUMN revision_number bigint NOT NULL DEFAULT 0;

-- Preserve the version when upgrading an existing history or reapplying this migration.
UPDATE professional_schedule_blocks AS block
SET revision_number = history.revisions
FROM (
    SELECT establishment_id, block_id, count(*) AS revisions
    FROM professional_schedule_block_revisions
    GROUP BY establishment_id, block_id
) AS history
WHERE (block.establishment_id, block.id) = (history.establishment_id, history.block_id);

ALTER TABLE professional_schedule_block_revisions
    ADD COLUMN impact_reference text,
    ADD COLUMN impact_request_digest bytea,
    ADD CONSTRAINT schedule_block_revision_confirmation_complete
        CHECK ((impact_reference IS NULL) = (impact_request_digest IS NULL));

CREATE UNIQUE INDEX schedule_block_revision_confirmation_idx
    ON professional_schedule_block_revisions (establishment_id, block_id, changed_by, impact_reference)
    WHERE impact_reference IS NOT NULL;

-- +goose Down
LOCK TABLE professional_schedule_blocks, professional_schedule_block_revisions IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM professional_schedule_block_revisions WHERE impact_reference IS NOT NULL) THEN
        RAISE EXCEPTION 'cannot roll back schedule block edit confirmations while confirmed impacts exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP INDEX schedule_block_revision_confirmation_idx;
ALTER TABLE professional_schedule_block_revisions
    DROP CONSTRAINT schedule_block_revision_confirmation_complete,
    DROP COLUMN impact_reference,
    DROP COLUMN impact_request_digest;
ALTER TABLE professional_schedule_blocks DROP COLUMN revision_number;
