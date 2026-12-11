-- name: InsertAppointment :one
INSERT INTO appointments (establishment_id, client_id, service_id, professional_id,
    starts_at, ends_at, price_cents, duration_minutes, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, COALESCE(sqlc.narg(created_at), statement_timestamp()))
RETURNING id, starts_at, ends_at, price_cents, duration_minutes;

-- name: GetAppointmentCreation :one
SELECT appointment.id, appointment.starts_at, appointment.ends_at, appointment.price_cents,
       appointment.duration_minutes, appointment.state, appointment.schedule_version,
       service.name AS service_name, professional.name AS professional_name, operation.request_digest
FROM appointment_creation_operations AS operation
JOIN appointments AS appointment
  ON (appointment.id, appointment.establishment_id) = (operation.appointment_id, operation.establishment_id)
JOIN services AS service ON (service.id, service.establishment_id) = (appointment.service_id, appointment.establishment_id)
JOIN professionals AS professional
  ON (professional.user_id, professional.establishment_id) = (appointment.professional_id, appointment.establishment_id)
WHERE operation.establishment_id = $1 AND operation.operation_key = $2;

-- name: RecordAppointmentCreation :exec
INSERT INTO appointment_creation_operations (establishment_id, operation_key, appointment_id, request_digest)
VALUES ($1, $2, $3, $4);

-- name: GetAppointmentReschedulingOperation :one
SELECT appointment_id, client_id, new_version, request_digest, changed_by
FROM appointment_reschedule_revisions
WHERE establishment_id = $1 AND operation_key = $2;

-- name: GetPublicReschedulingReservation :one
SELECT appointment.id, appointment.client_id, appointment.schedule_version, appointment.state,
       appointment.starts_at, appointment.ends_at, appointment.price_cents, appointment.duration_minutes,
       appointment.service_id, service.name AS service_name,
       appointment.professional_id, professional.name AS professional_name,
       establishment.customer_change_deadline_minutes
FROM appointments AS appointment
JOIN clients AS client ON (client.id, client.establishment_id) = (appointment.client_id, appointment.establishment_id)
JOIN services AS service ON (service.id, service.establishment_id) = (appointment.service_id, appointment.establishment_id)
JOIN professionals AS professional
  ON (professional.user_id, professional.establishment_id) = (appointment.professional_id, appointment.establishment_id)
JOIN establishments AS establishment ON establishment.id = appointment.establishment_id
WHERE appointment.establishment_id = sqlc.arg(establishment_id)
  AND appointment.id = sqlc.arg(appointment_id) AND client.normalized_phone = sqlc.arg(normalized_phone);

-- name: LockPublicReschedulingReservation :one
SELECT appointment.id
FROM appointments AS appointment
JOIN clients AS client ON (client.id, client.establishment_id) = (appointment.client_id, appointment.establishment_id)
WHERE appointment.establishment_id = sqlc.arg(establishment_id)
  AND appointment.id = sqlc.arg(appointment_id) AND client.normalized_phone = sqlc.arg(normalized_phone)
FOR UPDATE OF appointment
FOR SHARE OF client;

-- name: RescheduleAppointment :one
UPDATE appointments
SET service_id = sqlc.arg(service_id), professional_id = sqlc.arg(professional_id),
    starts_at = sqlc.arg(starts_at), ends_at = sqlc.arg(ends_at),
    price_cents = sqlc.arg(price_cents), duration_minutes = sqlc.arg(duration_minutes),
    schedule_version = schedule_version + 1
WHERE establishment_id = sqlc.arg(establishment_id)
  AND id = sqlc.arg(appointment_id) AND client_id = sqlc.arg(client_id)
  AND state = 'scheduled' AND schedule_version = sqlc.arg(previous_version)
RETURNING schedule_version;

-- name: RecordAppointmentReschedule :exec
INSERT INTO appointment_reschedule_revisions (
    establishment_id, appointment_id, client_id, changed_at, operation_key, request_digest,
    previous_version, new_version, previous_starts_at, previous_ends_at,
    previous_service_id, previous_professional_id, previous_price_cents, previous_duration_minutes,
    new_starts_at, new_ends_at, new_service_id, new_professional_id, new_price_cents, new_duration_minutes, changed_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21);

-- name: LockPublicBookingPair :one
SELECT service.price_cents, service.duration_minutes, service.name AS service_name,
       professional.name AS professional_name, establishment.minimum_booking_notice_minutes, establishment.booking_horizon_days
FROM professional_services AS pair
JOIN services AS service ON (service.id, service.establishment_id) = (pair.service_id, pair.establishment_id)
JOIN professionals AS professional ON (professional.user_id, professional.establishment_id) = (pair.professional_id, pair.establishment_id)
JOIN establishments AS establishment ON establishment.id = pair.establishment_id
WHERE pair.establishment_id = sqlc.arg(establishment_id) AND pair.professional_id = sqlc.arg(professional_id)
  AND pair.service_id = sqlc.arg(service_id) AND pair.active AND service.active
FOR SHARE OF service, pair;

-- name: CancelAppointmentsForBlock :execrows
WITH canceled AS (
    UPDATE appointments AS appointment
    SET state = 'canceled'
    FROM professional_schedule_blocks AS block
    WHERE appointment.establishment_id = sqlc.arg(establishment_id)
      AND appointment.professional_id = sqlc.arg(professional_id)
      AND appointment.id = ANY(sqlc.arg(appointment_ids)::uuid[])
      AND appointment.state = 'scheduled'
      AND block.establishment_id = appointment.establishment_id
      AND block.professional_id = appointment.professional_id
      AND block.id = sqlc.arg(block_id) AND block.cancelled_at IS NULL
      AND tstzrange(appointment.starts_at, appointment.ends_at, '[)') && tstzrange(block.starts_at, block.ends_at, '[)')
    RETURNING appointment.id, appointment.establishment_id
)
INSERT INTO appointment_state_changes (establishment_id, appointment_id, block_id,
    changed_by, changed_at, reason, previous_state, new_state)
SELECT establishment_id, id, sqlc.arg(block_id), sqlc.arg(changed_by), sqlc.arg(changed_at),
    sqlc.arg(reason), 'scheduled', 'canceled'
FROM canceled;

-- name: LockEstablishmentForPublicCancellation :one
SELECT customer_change_deadline_minutes
FROM establishments
WHERE id = $1
FOR SHARE;

-- name: LockPublicAppointmentForCancellation :one
SELECT appointment.client_id, appointment.starts_at, appointment.state, appointment.schedule_version
FROM appointments AS appointment
JOIN clients AS client ON (client.id, client.establishment_id) = (appointment.client_id, appointment.establishment_id)
WHERE appointment.establishment_id = sqlc.arg(establishment_id)
  AND appointment.id = sqlc.arg(appointment_id)
  AND client.normalized_phone = sqlc.arg(normalized_phone)
FOR UPDATE OF appointment
FOR SHARE OF client;

-- name: HasPublicAppointmentCancellation :one
SELECT EXISTS (
    SELECT 1 FROM appointment_state_changes
    WHERE establishment_id = sqlc.arg(establishment_id)
      AND appointment_id = sqlc.arg(appointment_id)
      AND client_id = sqlc.arg(client_id)
      AND public_schedule_version = sqlc.arg(schedule_version)::bigint
);

-- name: CancelPublicAppointment :execrows
WITH canceled AS (
    UPDATE appointments AS appointment
    SET state = 'canceled'
    WHERE appointment.establishment_id = sqlc.arg(establishment_id)
      AND appointment.id = sqlc.arg(appointment_id)
      AND appointment.state = 'scheduled'
    RETURNING appointment.id, appointment.establishment_id, appointment.client_id, appointment.schedule_version
)
INSERT INTO appointment_state_changes (establishment_id, appointment_id, client_id, changed_at, previous_state, new_state, public_schedule_version)
SELECT canceled.establishment_id, canceled.id, canceled.client_id, sqlc.arg(changed_at), 'scheduled', 'canceled', canceled.schedule_version
FROM canceled;

-- name: ApplyAgendaStateChange :execrows
WITH updated AS (
    UPDATE appointments AS reservation
    SET state = sqlc.arg(new_state), schedule_version = reservation.schedule_version + 1
    WHERE reservation.establishment_id = sqlc.arg(establishment_id) AND reservation.id = sqlc.arg(appointment_id)
      AND reservation.state = sqlc.arg(previous_state) AND reservation.schedule_version = sqlc.arg(previous_version)
    RETURNING reservation.establishment_id, reservation.id, reservation.state, reservation.schedule_version
)
INSERT INTO appointment_state_changes (establishment_id, appointment_id, changed_by, changed_at, reason,
    previous_state, new_state, previous_schedule_version, new_schedule_version)
SELECT updated.establishment_id, updated.id, sqlc.arg(changed_by), sqlc.arg(changed_at), sqlc.narg(reason),
    sqlc.arg(previous_state), updated.state, sqlc.arg(previous_version), updated.schedule_version
FROM updated;

-- name: GetAgendaStateChange :one
SELECT changed_by, reason, previous_state, new_state, new_schedule_version
FROM appointment_state_changes
WHERE establishment_id = sqlc.arg(establishment_id) AND appointment_id = sqlc.arg(appointment_id)
  AND previous_schedule_version = sqlc.arg(previous_version)::bigint;

-- name: ListScheduledAppointmentImpact :many
SELECT id
FROM appointments
WHERE establishment_id = sqlc.arg(establishment_id)
  AND professional_id = sqlc.arg(professional_id)
  AND state = 'scheduled'
  AND tstzrange(starts_at, ends_at, '[)') && tstzrange(sqlc.arg(starts_at)::timestamptz, sqlc.arg(ends_at)::timestamptz, '[)')
ORDER BY id;

-- name: ListPublicAppointmentLookup :many
SELECT appointment.id, appointment.starts_at, appointment.schedule_version,
       service.name AS service_name, professional.name AS professional_name
FROM (
    SELECT reservation.id, reservation.starts_at, reservation.schedule_version, reservation.service_id,
           reservation.professional_id, reservation.establishment_id
    FROM appointments AS reservation
    WHERE reservation.establishment_id = sqlc.arg(establishment_id)
      AND reservation.client_id = (
          SELECT client.id FROM clients AS client
          WHERE client.establishment_id = sqlc.arg(establishment_id)
            AND client.normalized_phone = sqlc.arg(normalized_phone)
      )
      AND reservation.state = 'scheduled'
      AND reservation.starts_at > sqlc.arg(reference_time)::timestamptz
      AND (reservation.starts_at, reservation.id) > (sqlc.arg(cursor_start)::timestamptz, sqlc.arg(cursor_id)::uuid)
    ORDER BY reservation.starts_at, reservation.id
    LIMIT sqlc.arg(page_size)
) AS appointment
JOIN services AS service
  ON (service.id, service.establishment_id) = (appointment.service_id, appointment.establishment_id)
JOIN professionals AS professional
  ON (professional.user_id, professional.establishment_id) = (appointment.professional_id, appointment.establishment_id)
ORDER BY appointment.starts_at, appointment.id;

-- name: GetOperationalAgendaTimeZone :one
SELECT time_zone
FROM establishments
WHERE id = sqlc.arg(establishment_id);

-- name: LockAgendaOwnerForWrite :one
SELECT active, password_change_required, credential_version
FROM users
WHERE id = sqlc.arg(user_id) AND establishment_id = sqlc.arg(establishment_id) AND role = 'owner'
FOR SHARE;

-- name: ListOperationalAgenda :many
WITH day_entries AS NOT MATERIALIZED (
    SELECT appointment.id, appointment.establishment_id, appointment.professional_id, appointment.service_id,
           appointment.client_id, appointment.starts_at, appointment.ends_at, appointment.state,
           appointment.schedule_version AS version, appointment.price_cents,
           false AS is_walk_in, NULL::timestamptz AS registered_at
    FROM appointments AS appointment
    WHERE appointment.establishment_id = sqlc.arg(establishment_id)
      AND (sqlc.narg(professional_id)::uuid IS NULL OR appointment.professional_id = sqlc.narg(professional_id))
      -- Bound the index scan in UTC, then check the civil date so both occurrences of a repeated midnight are included.
      AND appointment.starts_at >= ((sqlc.arg(local_date)::date - 1)::timestamp AT TIME ZONE 'UTC')
      AND appointment.starts_at < ((sqlc.arg(local_date)::date + 2)::timestamp AT TIME ZONE 'UTC')
      AND (appointment.starts_at AT TIME ZONE sqlc.arg(time_zone)::text)::date = sqlc.arg(local_date)::date

    UNION ALL

    SELECT walk_in.id, walk_in.establishment_id, walk_in.professional_id, walk_in.service_id,
           walk_in.client_id, walk_in.occurred_at, NULL, 'completed',
           walk_in.walk_in_version, walk_in.service_price_cents, true, walk_in.registered_at
    FROM service_records AS walk_in
    WHERE walk_in.establishment_id = sqlc.arg(establishment_id)
      AND walk_in.appointment_id IS NULL
      AND (sqlc.narg(professional_id)::uuid IS NULL OR walk_in.professional_id = sqlc.narg(professional_id))
      AND walk_in.occurred_at >= ((sqlc.arg(local_date)::date - 1)::timestamp AT TIME ZONE 'UTC')
      AND walk_in.occurred_at < ((sqlc.arg(local_date)::date + 2)::timestamp AT TIME ZONE 'UTC')
      AND (walk_in.occurred_at AT TIME ZONE sqlc.arg(time_zone)::text)::date = sqlc.arg(local_date)::date
), requested_page AS MATERIALIZED (
    -- Locate within the same filtered order used by the daily list, including tied starts.
    SELECT COALESCE((
        SELECT ((SELECT count(*)
                 FROM day_entries AS preceding
                 WHERE (preceding.starts_at, preceding.id) < (target.starts_at, target.id))
                / sqlc.arg(page_limit)::integer * sqlc.arg(page_limit)::integer)::integer
        FROM day_entries AS target
        WHERE target.id = sqlc.narg(appointment_id)::uuid AND NOT target.is_walk_in
    ), sqlc.arg(page_offset)::integer)::integer AS page_offset
)
SELECT entry.id, entry.professional_id, entry.service_id, client.name AS client_name,
       professional.name AS professional_name, service.name AS service_name,
       entry.starts_at, entry.ends_at, entry.state, entry.version, entry.price_cents, entry.is_walk_in, entry.registered_at,
       record.charged_amount_cents, record.payment_method, record.commission_amount_cents, record.completed_at, record.voided_at,
       requested_page.page_offset
FROM (
    SELECT id, establishment_id, professional_id, service_id, client_id, starts_at, ends_at, state, version,
           price_cents, is_walk_in, registered_at
    FROM day_entries
    ORDER BY starts_at, id
    LIMIT (sqlc.arg(page_limit)::integer + 1) OFFSET (SELECT page_offset FROM requested_page)
) AS entry
CROSS JOIN requested_page
LEFT JOIN clients AS client
  ON (client.id, client.establishment_id) = (entry.client_id, entry.establishment_id)
JOIN services AS service
  ON (service.id, service.establishment_id) = (entry.service_id, entry.establishment_id)
JOIN professionals AS professional
  ON (professional.user_id, professional.establishment_id) = (entry.professional_id, entry.establishment_id)
LEFT JOIN service_records AS record
  ON record.establishment_id = entry.establishment_id
  -- Earlier voided records stay out, so each appointment is listed once.
  AND record.id = CASE WHEN entry.is_walk_in THEN entry.id ELSE (
      SELECT latest.id
      FROM service_records AS latest
      WHERE latest.establishment_id = entry.establishment_id AND latest.appointment_id = entry.id
        AND entry.state = 'completed'
        AND (latest.voided_schedule_version = entry.version OR latest.voided_schedule_version IS NULL)
      ORDER BY (latest.voided_at IS NULL) DESC, latest.voided_schedule_version DESC NULLS LAST,
               latest.completed_at DESC, latest.id DESC
      LIMIT 1
  ) END
ORDER BY entry.starts_at, entry.id;

-- name: GetAgendaReservation :one
SELECT id, client_id, professional_id, service_id, starts_at, ends_at, price_cents, duration_minutes, state, schedule_version
FROM appointments
WHERE establishment_id = sqlc.arg(establishment_id)
  AND id = sqlc.arg(appointment_id)
  AND (sqlc.narg(professional_id)::uuid IS NULL OR professional_id = sqlc.narg(professional_id));

-- name: LockAgendaReservation :one
SELECT id, client_id, professional_id, service_id, starts_at, ends_at, price_cents, duration_minutes, state, schedule_version
FROM appointments
WHERE establishment_id = sqlc.arg(establishment_id)
  AND id = sqlc.arg(appointment_id)
  AND (sqlc.narg(professional_id)::uuid IS NULL OR professional_id = sqlc.narg(professional_id))
FOR UPDATE;

-- name: GetAgendaBooking :one
SELECT appointment.id, appointment.professional_id, appointment.service_id, client.name AS client_name,
       professional.name AS professional_name, service.name AS service_name, appointment.starts_at, appointment.ends_at,
       appointment.state, appointment.schedule_version, appointment.price_cents, appointment.duration_minutes,
       record.charged_amount_cents, record.payment_method, record.commission_amount_cents, record.completed_at, record.voided_at
FROM appointments AS appointment
JOIN clients AS client
  ON (client.id, client.establishment_id) = (appointment.client_id, appointment.establishment_id)
JOIN services AS service
  ON (service.id, service.establishment_id) = (appointment.service_id, appointment.establishment_id)
JOIN professionals AS professional
  ON (professional.user_id, professional.establishment_id) = (appointment.professional_id, appointment.establishment_id)
LEFT JOIN service_records AS record
  ON record.establishment_id = appointment.establishment_id
  -- Earlier voided records stay out, so each appointment is listed once.
  AND record.id = (
      SELECT latest.id
      FROM service_records AS latest
      WHERE latest.establishment_id = appointment.establishment_id AND latest.appointment_id = appointment.id
        AND appointment.state = 'completed'
        AND (latest.voided_schedule_version = appointment.schedule_version OR latest.voided_schedule_version IS NULL)
      ORDER BY (latest.voided_at IS NULL) DESC, latest.voided_schedule_version DESC NULLS LAST,
               latest.completed_at DESC, latest.id DESC
      LIMIT 1
  )
WHERE appointment.establishment_id = sqlc.arg(establishment_id)
  AND appointment.id = sqlc.arg(appointment_id)
  AND (sqlc.narg(professional_id)::uuid IS NULL OR appointment.professional_id = sqlc.narg(professional_id));
