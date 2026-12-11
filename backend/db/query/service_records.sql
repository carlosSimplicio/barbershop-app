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
