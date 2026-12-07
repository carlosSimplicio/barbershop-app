-- +goose Up
CREATE TABLE appointment_creation_operations (
    establishment_id uuid NOT NULL,
    operation_key uuid NOT NULL,
    appointment_id uuid NOT NULL,
    request_digest bytea NOT NULL,
    PRIMARY KEY (establishment_id, operation_key),
    FOREIGN KEY (appointment_id, establishment_id)
        REFERENCES appointments (id, establishment_id) ON DELETE RESTRICT
);

-- +goose Down
LOCK TABLE appointment_creation_operations IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM appointment_creation_operations) THEN
        RAISE EXCEPTION 'cannot roll back appointment creation while operation records exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE appointment_creation_operations;
