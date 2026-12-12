-- +goose Up
ALTER TABLE expense_changes
    ADD COLUMN edit_request_digest bytea,
    ADD CONSTRAINT expense_changes_edit_request_digest_check CHECK (
        edit_request_digest IS NULL OR (kind = 'edited' AND octet_length(edit_request_digest) = 32)
    );

-- +goose Down
ALTER TABLE expense_changes DROP COLUMN edit_request_digest;
