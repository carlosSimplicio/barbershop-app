-- name: InsertAppointmentServiceRecord :execrows
INSERT INTO service_records (
    establishment_id, appointment_id, professional_id, service_id, charged_amount_cents, payment_method,
    commission_rate_basis_points, commission_rule_amount_cents, commission_amount_cents,
    occurred_at, completed_at, completed_by
)
SELECT appointment.establishment_id, appointment.id, appointment.professional_id, appointment.service_id,
       sqlc.arg(charged_amount_cents), sqlc.narg(payment_method),
       sqlc.narg(commission_rate_basis_points), sqlc.narg(commission_rule_amount_cents), sqlc.arg(commission_amount_cents),
       appointment.starts_at, sqlc.arg(completed_at), sqlc.arg(completed_by)
FROM appointments AS appointment
WHERE appointment.establishment_id = sqlc.arg(establishment_id)
  AND appointment.id = sqlc.arg(appointment_id)
  AND appointment.state = 'completed';

-- name: GetCurrentServiceRecord :one
SELECT id, charged_amount_cents, payment_method, commission_rate_basis_points, commission_rule_amount_cents, commission_amount_cents
FROM service_records
WHERE establishment_id = sqlc.arg(establishment_id) AND appointment_id = sqlc.arg(appointment_id)
  AND voided_at IS NULL;

-- name: AdvanceCompletedAppointmentVersion :execrows
UPDATE appointments
SET schedule_version = schedule_version + 1
WHERE establishment_id = sqlc.arg(establishment_id) AND id = sqlc.arg(appointment_id)
  AND state = 'completed' AND schedule_version = sqlc.arg(previous_version);

-- name: CorrectServiceRecord :execrows
WITH previous AS (
    SELECT original.id, original.establishment_id, original.appointment_id,
           original.charged_amount_cents, original.payment_method, original.commission_amount_cents
    FROM service_records AS original
    WHERE original.establishment_id = sqlc.arg(establishment_id) AND original.id = sqlc.arg(service_record_id)
      AND original.voided_at IS NULL
), updated AS (
    UPDATE service_records AS record
    SET charged_amount_cents = sqlc.arg(charged_amount_cents), payment_method = sqlc.narg(payment_method),
        commission_amount_cents = sqlc.arg(commission_amount_cents)
    FROM previous
    WHERE (record.id, record.establishment_id) = (previous.id, previous.establishment_id)
    RETURNING record.id, record.charged_amount_cents, record.payment_method, record.commission_amount_cents
)
INSERT INTO service_record_corrections (
    establishment_id, service_record_id, appointment_id, corrected_by, corrected_at, reason,
    previous_schedule_version, new_schedule_version,
    previous_charged_amount_cents, previous_payment_method, previous_commission_amount_cents,
    new_charged_amount_cents, new_payment_method, new_commission_amount_cents
)
SELECT previous.establishment_id, previous.id, previous.appointment_id, sqlc.arg(corrected_by), sqlc.arg(corrected_at), sqlc.arg(reason),
       sqlc.arg(previous_version)::bigint, sqlc.arg(previous_version)::bigint + 1,
       previous.charged_amount_cents, previous.payment_method, previous.commission_amount_cents,
       updated.charged_amount_cents, updated.payment_method, updated.commission_amount_cents
FROM previous
JOIN updated ON updated.id = previous.id;

-- name: GetServiceRecordCorrection :one
SELECT corrected_by, reason, new_schedule_version, new_charged_amount_cents, new_payment_method
FROM service_record_corrections
WHERE establishment_id = sqlc.arg(establishment_id) AND appointment_id = sqlc.arg(appointment_id)
  AND previous_schedule_version = sqlc.arg(previous_version);

-- name: VoidCurrentServiceRecord :execrows
UPDATE service_records
SET voided_at = sqlc.arg(voided_at), voided_by = sqlc.arg(voided_by), void_reason = sqlc.arg(void_reason),
    voided_schedule_version = sqlc.arg(voided_schedule_version)::bigint
WHERE establishment_id = sqlc.arg(establishment_id) AND appointment_id = sqlc.arg(appointment_id)
  AND voided_at IS NULL;

-- name: GetServiceRecordVoidForVersion :one
SELECT voided_by, void_reason
FROM service_records
WHERE establishment_id = sqlc.arg(establishment_id) AND appointment_id = sqlc.arg(appointment_id)
  AND voided_at IS NOT NULL
  AND (voided_schedule_version = sqlc.arg(schedule_version)::bigint OR voided_schedule_version IS NULL)
-- The timestamps are only used to preserve replay for voids recorded before versions were stored.
ORDER BY voided_schedule_version DESC NULLS LAST, voided_at DESC, completed_at DESC, id DESC
LIMIT 1;
