-- name: GetFinancialRecordsTimeZone :one
SELECT time_zone
FROM establishments
WHERE id = sqlc.arg(establishment_id);

-- name: ListFinancialRecords :many
SELECT record.id, record.appointment_id, record.professional_id, professional.name AS professional_name,
       record.service_id, service.name AS service_name, client.name AS client_name,
       record.occurred_at, record.completed_at, record.charged_amount_cents, record.payment_method,
       record.commission_amount_cents, record.voided_at
FROM service_records AS record
LEFT JOIN appointments AS appointment
  ON (appointment.id, appointment.establishment_id) = (record.appointment_id, record.establishment_id)
LEFT JOIN clients AS client
  ON (client.id, client.establishment_id) = (COALESCE(record.client_id, appointment.client_id), record.establishment_id)
JOIN services AS service
  ON (service.id, service.establishment_id) = (record.service_id, record.establishment_id)
JOIN professionals AS professional
  ON (professional.user_id, professional.establishment_id) = (record.professional_id, record.establishment_id)
WHERE record.establishment_id = sqlc.arg(establishment_id)
  AND (sqlc.narg(professional_id)::uuid IS NULL OR record.professional_id = sqlc.narg(professional_id))
  -- Bound the index scan in UTC, then check the civil date so repeated or skipped midnights stay in their day.
  AND record.completed_at >= ((sqlc.arg(start_date)::date - 1)::timestamp AT TIME ZONE 'UTC')
  AND record.completed_at < ((sqlc.arg(end_date)::date + 2)::timestamp AT TIME ZONE 'UTC')
  AND (record.completed_at AT TIME ZONE sqlc.arg(time_zone)::text)::date
      BETWEEN sqlc.arg(start_date)::date AND sqlc.arg(end_date)::date
ORDER BY record.completed_at DESC, record.id DESC
LIMIT (sqlc.arg(page_limit)::integer + 1) OFFSET sqlc.arg(page_offset)::integer;

-- name: SummarizeFinancialRecords :one
-- Voided records stay listed but never count toward the indicators.
SELECT count(*) FILTER (WHERE record.voided_at IS NULL)::bigint AS completed_count,
       COALESCE(sum(record.charged_amount_cents) FILTER (WHERE record.voided_at IS NULL), 0)::bigint AS revenue_cents,
       COALESCE(sum(record.commission_amount_cents) FILTER (WHERE record.voided_at IS NULL), 0)::bigint AS commission_cents
FROM service_records AS record
WHERE record.establishment_id = sqlc.arg(establishment_id)
  AND (sqlc.narg(professional_id)::uuid IS NULL OR record.professional_id = sqlc.narg(professional_id))
  -- Bound the index scan in UTC, then check the civil date so repeated or skipped midnights stay in their day.
  AND record.completed_at >= ((sqlc.arg(start_date)::date - 1)::timestamp AT TIME ZONE 'UTC')
  AND record.completed_at < ((sqlc.arg(end_date)::date + 2)::timestamp AT TIME ZONE 'UTC')
  AND (record.completed_at AT TIME ZONE sqlc.arg(time_zone)::text)::date
      BETWEEN sqlc.arg(start_date)::date AND sqlc.arg(end_date)::date;
