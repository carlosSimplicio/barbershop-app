-- name: GetPublicAvailabilityPair :one
SELECT e.time_zone, e.minimum_booking_notice_minutes, e.booking_horizon_days, s.duration_minutes, s.price_cents
FROM professional_services AS ps
JOIN establishments AS e ON e.id = ps.establishment_id
JOIN services AS s ON s.id = ps.service_id AND s.establishment_id = ps.establishment_id
JOIN professionals AS p ON p.user_id = ps.professional_id AND p.establishment_id = ps.establishment_id
JOIN users AS u ON u.id = p.user_id AND u.establishment_id = p.establishment_id
WHERE ps.establishment_id = sqlc.arg(establishment_id)
  AND ps.professional_id = sqlc.arg(professional_id) AND ps.service_id = sqlc.arg(service_id)
  AND ps.active AND s.active AND u.active AND u.role = 'professional';

-- name: ListPublicAvailabilityWorkPeriods :many
SELECT weekday, start_minute, end_minute
FROM professional_work_periods
WHERE establishment_id = sqlc.arg(establishment_id) AND professional_id = sqlc.arg(professional_id)
  AND weekday = ANY(sqlc.arg(weekdays)::smallint[]);

-- name: ListUnblockedPublicAvailabilityCandidates :many
-- Keep the overlap inside a limited lookup per candidate, including under a generic plan.
SELECT candidate.candidate_number::integer AS candidate_number
FROM unnest(sqlc.arg(candidate_ranges)::tstzrange[])
    WITH ORDINALITY AS candidate(during, candidate_number)
LEFT JOIN LATERAL (
    SELECT true AS overlaps
    FROM professional_schedule_blocks AS block
    WHERE block.establishment_id = sqlc.arg(establishment_id)
      AND block.professional_id = sqlc.arg(professional_id)
      AND block.cancelled_at IS NULL
      AND tstzrange(block.starts_at, block.ends_at, '[)') && candidate.during
    LIMIT 1
) AS block_conflict ON true
LEFT JOIN LATERAL (
    SELECT true AS overlaps
    FROM appointments AS appointment
    WHERE appointment.establishment_id = sqlc.arg(establishment_id)
      AND appointment.professional_id = sqlc.arg(professional_id)
      AND appointment.state = 'scheduled'
      AND (sqlc.narg(ignored_appointment_id)::uuid IS NULL OR appointment.id <> sqlc.narg(ignored_appointment_id)::uuid)
      AND tstzrange(appointment.starts_at, appointment.ends_at, '[)') && candidate.during
    LIMIT 1
) AS appointment_conflict ON true
WHERE block_conflict.overlaps IS NULL AND appointment_conflict.overlaps IS NULL
ORDER BY candidate.candidate_number;
