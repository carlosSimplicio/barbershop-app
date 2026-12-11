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

-- name: LockWalkIn :one
SELECT id, professional_id, walk_in_version, charged_amount_cents, payment_method,
       commission_rate_basis_points, commission_rule_amount_cents, voided_at, voided_by, void_reason
FROM service_records
WHERE establishment_id = sqlc.arg(establishment_id) AND id = sqlc.arg(walk_in_id) AND appointment_id IS NULL
FOR UPDATE;

-- name: AdvanceWalkInVersion :execrows
UPDATE service_records
SET walk_in_version = walk_in_version + 1
WHERE establishment_id = sqlc.arg(establishment_id) AND id = sqlc.arg(walk_in_id) AND appointment_id IS NULL
  AND voided_at IS NULL AND walk_in_version = sqlc.arg(previous_version)::bigint;

-- name: GetWalkInCorrection :one
SELECT corrected_by, reason, new_schedule_version, new_charged_amount_cents, new_payment_method
FROM service_record_corrections
WHERE establishment_id = sqlc.arg(establishment_id) AND service_record_id = sqlc.arg(walk_in_id) AND appointment_id IS NULL
  AND previous_schedule_version = sqlc.arg(previous_version);

-- name: VoidWalkIn :execrows
UPDATE service_records
SET voided_at = sqlc.arg(voided_at), voided_by = sqlc.arg(voided_by), void_reason = sqlc.arg(void_reason),
    walk_in_version = walk_in_version + 1
WHERE establishment_id = sqlc.arg(establishment_id) AND id = sqlc.arg(walk_in_id) AND appointment_id IS NULL
  AND voided_at IS NULL AND walk_in_version = sqlc.arg(previous_version)::bigint;

-- name: ListWalkInHistory :many
WITH history AS (
    SELECT record.id, 'walk_in_registration'::text AS kind, record.registered_at AS changed_at, 0::bigint AS version_order,
           record.completed_by AS actor_id, ''::text AS reason,
           0::integer AS previous_charged_amount_cents, ''::text AS previous_payment_method, 0::integer AS previous_commission_amount_cents,
           0::integer AS new_charged_amount_cents, ''::text AS new_payment_method, 0::integer AS new_commission_amount_cents
    FROM service_records AS record
    WHERE record.establishment_id = sqlc.arg(establishment_id) AND record.id = sqlc.arg(walk_in_id)
      AND record.appointment_id IS NULL

    UNION ALL

    SELECT correction.id, 'receipt_correction', correction.corrected_at, correction.new_schedule_version,
           correction.corrected_by, correction.reason,
           correction.previous_charged_amount_cents, COALESCE(correction.previous_payment_method, ''), correction.previous_commission_amount_cents,
           correction.new_charged_amount_cents, COALESCE(correction.new_payment_method, ''), correction.new_commission_amount_cents
    FROM service_record_corrections AS correction
    WHERE correction.establishment_id = sqlc.arg(establishment_id) AND correction.service_record_id = sqlc.arg(walk_in_id)
      AND correction.appointment_id IS NULL

    UNION ALL

    SELECT record.id, 'receipt_void', record.voided_at, record.walk_in_version,
           record.voided_by, record.void_reason,
           record.charged_amount_cents, COALESCE(record.payment_method, ''), record.commission_amount_cents,
           0, '', 0
    FROM service_records AS record
    WHERE record.establishment_id = sqlc.arg(establishment_id) AND record.id = sqlc.arg(walk_in_id)
      AND record.appointment_id IS NULL AND record.voided_at IS NOT NULL
)
SELECT history.id::text AS id, history.kind, history.changed_at, actor.role AS actor_role,
       COALESCE(actor_professional.name, '') AS actor_name, history.reason,
       history.previous_charged_amount_cents, history.previous_payment_method, history.previous_commission_amount_cents,
       history.new_charged_amount_cents, history.new_payment_method, history.new_commission_amount_cents
FROM history
JOIN users AS actor
  ON (actor.id, actor.establishment_id) = (history.actor_id, sqlc.arg(establishment_id))
LEFT JOIN professionals AS actor_professional
  ON (actor_professional.user_id, actor_professional.establishment_id) = (actor.id, actor.establishment_id)
-- Each change has its own version, which stays ordered even if the clock moves backward.
ORDER BY history.version_order DESC
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);
