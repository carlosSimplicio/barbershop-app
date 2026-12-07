-- name: InsertClientIfAbsent :one
INSERT INTO clients (establishment_id, name, normalized_phone)
VALUES ($1, $2, $3)
ON CONFLICT (establishment_id, normalized_phone) DO NOTHING
RETURNING id;

-- name: GetClientIDByPhone :one
SELECT id
FROM clients
WHERE establishment_id = $1 AND normalized_phone = $2;
