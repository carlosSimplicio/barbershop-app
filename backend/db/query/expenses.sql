-- name: ListExpenseDefaultCategories :many
SELECT code, name
FROM expense_default_categories
ORDER BY position;

-- name: ListExpenseCategories :many
SELECT id, name, active
FROM expense_categories
WHERE establishment_id = sqlc.arg(establishment_id)
-- A fixed collation keeps accented names in order whatever the database locale is.
ORDER BY name_key COLLATE "pt-BR-x-icu", id;

-- name: CreateExpenseCategory :one
INSERT INTO expense_categories (establishment_id, name, name_key)
VALUES (sqlc.arg(establishment_id), sqlc.arg(name), sqlc.arg(name_key))
RETURNING id, name, active;

-- name: UpdateExpenseCategory :one
UPDATE expense_categories SET
    name = COALESCE(sqlc.narg(name)::text, name),
    name_key = COALESCE(sqlc.narg(name_key)::text, name_key),
    active = COALESCE(sqlc.narg(active)::boolean, active),
    updated_at = CASE
        WHEN name IS DISTINCT FROM COALESCE(sqlc.narg(name)::text, name)
            OR active IS DISTINCT FROM COALESCE(sqlc.narg(active)::boolean, active)
        THEN statement_timestamp() ELSE updated_at END
WHERE id = sqlc.arg(id) AND establishment_id = sqlc.arg(establishment_id)
RETURNING id, name, active;
