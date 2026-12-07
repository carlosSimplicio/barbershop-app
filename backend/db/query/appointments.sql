-- name: InsertAppointment :one
INSERT INTO appointments (establishment_id, client_id, service_id, professional_id,
    starts_at, ends_at, price_cents, duration_minutes, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, COALESCE(sqlc.narg(created_at), statement_timestamp()))
RETURNING id, starts_at, ends_at, price_cents, duration_minutes;

-- name: GetAppointmentCreation :one
SELECT appointment.id, appointment.starts_at, appointment.ends_at, appointment.price_cents,
       appointment.duration_minutes, operation.request_digest
FROM appointment_creation_operations AS operation
JOIN appointments AS appointment
  ON (appointment.id, appointment.establishment_id) = (operation.appointment_id, operation.establishment_id)
WHERE operation.establishment_id = $1 AND operation.operation_key = $2;

-- name: RecordAppointmentCreation :exec
INSERT INTO appointment_creation_operations (establishment_id, operation_key, appointment_id, request_digest)
VALUES ($1, $2, $3, $4);

-- name: LockPublicBookingPair :one
SELECT service.price_cents, service.duration_minutes, establishment.minimum_booking_notice_minutes, establishment.booking_horizon_days
FROM professional_services AS pair
JOIN services AS service ON (service.id, service.establishment_id) = (pair.service_id, pair.establishment_id)
JOIN establishments AS establishment ON establishment.id = pair.establishment_id
WHERE pair.establishment_id = sqlc.arg(establishment_id) AND pair.professional_id = sqlc.arg(professional_id)
  AND pair.service_id = sqlc.arg(service_id) AND pair.active AND service.active
FOR SHARE OF service, pair;
