-- name: GetPublicAvailabilityPair :one
SELECT e.time_zone, e.minimum_booking_notice_minutes, e.booking_horizon_days, s.duration_minutes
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

-- name: ListPublicAvailabilityBlocks :many
SELECT starts_at, ends_at
FROM professional_schedule_blocks
WHERE establishment_id = sqlc.arg(establishment_id) AND professional_id = sqlc.arg(professional_id)
  AND cancelled_at IS NULL
  AND tstzrange(starts_at, ends_at, '[)') && tstzrange(sqlc.arg(window_start)::timestamptz, sqlc.arg(window_end)::timestamptz, '[)');
