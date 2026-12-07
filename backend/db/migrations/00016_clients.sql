-- +goose Up
CREATE TABLE clients (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    establishment_id uuid NOT NULL REFERENCES establishments (id) ON DELETE RESTRICT,
    name text NOT NULL,
    normalized_phone text NOT NULL,
    UNIQUE (id, establishment_id),
    UNIQUE (establishment_id, normalized_phone)
);

-- +goose Down
LOCK TABLE clients IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM clients) THEN
        RAISE EXCEPTION 'cannot roll back clients while client records exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE clients;
