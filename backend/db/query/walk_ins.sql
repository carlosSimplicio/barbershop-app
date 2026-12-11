-- name: GetWalkInCreation :one
SELECT service_record_id, request_digest
FROM walk_in_creation_operations
WHERE establishment_id = $1 AND operation_key = $2;

-- name: RecordWalkInCreation :exec
INSERT INTO walk_in_creation_operations (establishment_id, operation_key, service_record_id, request_digest)
VALUES ($1, $2, $3, $4);

-- name: InsertWalkIn :one
INSERT INTO service_records (
    establishment_id, professional_id, service_id, client_id, service_price_cents, charged_amount_cents, payment_method,
    commission_rate_basis_points, commission_rule_amount_cents, commission_amount_cents,
    occurred_at, completed_at, completed_by, registered_at, walk_in_version
)
VALUES (
    sqlc.arg(establishment_id), sqlc.arg(professional_id), sqlc.arg(service_id), sqlc.narg(client_id),
    sqlc.arg(service_price_cents), sqlc.arg(charged_amount_cents), sqlc.narg(payment_method),
    sqlc.narg(commission_rate_basis_points), sqlc.narg(commission_rule_amount_cents), sqlc.arg(commission_amount_cents),
    -- Revenue is recognized when the service happened, even if it is registered later.
    sqlc.arg(occurred_at), sqlc.arg(occurred_at), sqlc.arg(registered_by), sqlc.arg(registered_at), 0
)
RETURNING id;

-- name: GetWalkIn :one
SELECT record.id, record.professional_id, record.service_id, client.name AS client_name,
       professional.name AS professional_name, service.name AS service_name,
       record.occurred_at, record.registered_at, record.walk_in_version, record.service_price_cents,
       record.charged_amount_cents, record.payment_method, record.commission_amount_cents, record.completed_at, record.voided_at
FROM service_records AS record
JOIN services AS service
  ON (service.id, service.establishment_id) = (record.service_id, record.establishment_id)
JOIN professionals AS professional
  ON (professional.user_id, professional.establishment_id) = (record.professional_id, record.establishment_id)
LEFT JOIN clients AS client
  ON (client.id, client.establishment_id) = (record.client_id, record.establishment_id)
WHERE record.establishment_id = sqlc.arg(establishment_id)
  AND record.id = sqlc.arg(walk_in_id)
  AND record.appointment_id IS NULL
  AND (sqlc.narg(professional_id)::uuid IS NULL OR record.professional_id = sqlc.narg(professional_id));
