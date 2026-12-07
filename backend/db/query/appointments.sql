-- name: InsertAppointment :one
INSERT INTO appointments (establishment_id, client_id, service_id, professional_id,
    starts_at, ends_at, price_cents, duration_minutes)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, starts_at, ends_at, price_cents, duration_minutes;
