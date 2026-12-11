-- name: ListOperationalAppointmentHistory :many
WITH history AS (
    SELECT change.id::text AS id, 'state_change'::text AS kind, change.changed_at,
           COALESCE(change.new_schedule_version, change.public_schedule_version, -1::bigint) AS version_order,
           CASE WHEN change.client_id IS NOT NULL THEN 'client'
                WHEN change.block_id IS NOT NULL THEN 'block'
                ELSE 'staff' END AS source,
           COALESCE(actor.role, '') AS actor_role,
           COALESCE(actor_professional.name, '') AS actor_name,
           change.previous_state, change.new_state, COALESCE(change.reason, '') AS reason,
           NULL::timestamptz AS previous_starts_at, NULL::timestamptz AS previous_ends_at,
           ''::text AS previous_professional_name, ''::text AS previous_service_name,
           0::integer AS previous_price_cents, 0::integer AS previous_duration_minutes,
           NULL::timestamptz AS new_starts_at, NULL::timestamptz AS new_ends_at,
           ''::text AS new_professional_name, ''::text AS new_service_name,
           0::integer AS new_price_cents, 0::integer AS new_duration_minutes,
           0::integer AS previous_charged_amount_cents, ''::text AS previous_payment_method, 0::integer AS previous_commission_amount_cents,
           0::integer AS new_charged_amount_cents, ''::text AS new_payment_method, 0::integer AS new_commission_amount_cents
    FROM appointment_state_changes AS change
    LEFT JOIN users AS actor
      ON (actor.id, actor.establishment_id) = (change.changed_by, change.establishment_id)
    LEFT JOIN professionals AS actor_professional
      ON (actor_professional.user_id, actor_professional.establishment_id) = (actor.id, actor.establishment_id)
    WHERE change.establishment_id = sqlc.arg(establishment_id)
      AND change.appointment_id = sqlc.arg(appointment_id)

    UNION ALL

    SELECT revision.new_version::text, 'rescheduling'::text, revision.changed_at, revision.new_version,
           CASE WHEN revision.changed_by IS NULL THEN 'client' ELSE 'staff' END,
           COALESCE(actor.role, ''), COALESCE(actor_professional.name, ''),
           ''::text, ''::text, ''::text,
           revision.previous_starts_at, revision.previous_ends_at, previous_professional.name, previous_service.name,
           revision.previous_price_cents, revision.previous_duration_minutes,
           revision.new_starts_at, revision.new_ends_at, new_professional.name, new_service.name,
           revision.new_price_cents, revision.new_duration_minutes,
           0, '', 0, 0, '', 0
    FROM appointment_reschedule_revisions AS revision
    JOIN professionals AS previous_professional
      ON (previous_professional.user_id, previous_professional.establishment_id) = (revision.previous_professional_id, revision.establishment_id)
    JOIN professionals AS new_professional
      ON (new_professional.user_id, new_professional.establishment_id) = (revision.new_professional_id, revision.establishment_id)
    JOIN services AS previous_service
      ON (previous_service.id, previous_service.establishment_id) = (revision.previous_service_id, revision.establishment_id)
    JOIN services AS new_service
      ON (new_service.id, new_service.establishment_id) = (revision.new_service_id, revision.establishment_id)
    LEFT JOIN users AS actor
      ON (actor.id, actor.establishment_id) = (revision.changed_by, revision.establishment_id)
    LEFT JOIN professionals AS actor_professional
      ON (actor_professional.user_id, actor_professional.establishment_id) = (actor.id, actor.establishment_id)
    WHERE revision.establishment_id = sqlc.arg(establishment_id)
      AND revision.appointment_id = sqlc.arg(appointment_id)

    UNION ALL

    SELECT correction.id::text, 'receipt_correction'::text, correction.corrected_at, correction.new_schedule_version,
           'staff', actor.role, '', '', '', correction.reason,
           NULL, NULL, '', '', 0, 0, NULL, NULL, '', '', 0, 0,
           correction.previous_charged_amount_cents, COALESCE(correction.previous_payment_method, ''), correction.previous_commission_amount_cents,
           correction.new_charged_amount_cents, COALESCE(correction.new_payment_method, ''), correction.new_commission_amount_cents
    FROM service_record_corrections AS correction
    JOIN users AS actor
      ON (actor.id, actor.establishment_id) = (correction.corrected_by, correction.establishment_id)
    WHERE correction.establishment_id = sqlc.arg(establishment_id)
      AND correction.appointment_id = sqlc.arg(appointment_id)

    UNION ALL

    -- A void shares the instant of the state change that caused it and is listed right after it.
    SELECT record.id::text, 'receipt_void'::text, record.voided_at, -1::bigint,
           'staff', actor.role, '', '', '', record.void_reason,
           NULL, NULL, '', '', 0, 0, NULL, NULL, '', '', 0, 0,
           record.charged_amount_cents, COALESCE(record.payment_method, ''), record.commission_amount_cents,
           0, '', 0
    FROM service_records AS record
    JOIN users AS actor
      ON (actor.id, actor.establishment_id) = (record.voided_by, record.establishment_id)
    WHERE record.establishment_id = sqlc.arg(establishment_id)
      AND record.appointment_id = sqlc.arg(appointment_id)
      AND record.voided_at IS NOT NULL
)
SELECT id, kind, changed_at, source, actor_role, actor_name, previous_state, new_state, reason,
       previous_starts_at, previous_ends_at, previous_professional_name, previous_service_name,
       previous_price_cents, previous_duration_minutes,
       new_starts_at, new_ends_at, new_professional_name, new_service_name, new_price_cents, new_duration_minutes,
       previous_charged_amount_cents, previous_payment_method, previous_commission_amount_cents,
       new_charged_amount_cents, new_payment_method, new_commission_amount_cents
FROM history
ORDER BY changed_at DESC, version_order DESC, kind DESC, id DESC
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);
