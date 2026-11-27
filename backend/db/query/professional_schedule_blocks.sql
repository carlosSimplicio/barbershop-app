-- name: ListProfessionalScheduleBlocks :many
SELECT e.time_zone, b.id, b.starts_at, b.ends_at, b.reason, b.cancelled_at
FROM professionals AS p
JOIN users AS u ON (u.id, u.establishment_id) = (p.user_id, p.establishment_id)
JOIN establishments AS e ON e.id = p.establishment_id
LEFT JOIN LATERAL (
    (
        SELECT upcoming.id, upcoming.starts_at, upcoming.ends_at, upcoming.reason, upcoming.cancelled_at
        FROM professional_schedule_blocks AS upcoming
        WHERE NOT sqlc.arg(include_history)::boolean
          AND upcoming.establishment_id = p.establishment_id AND upcoming.professional_id = p.user_id
          AND upcoming.cancelled_at IS NULL AND upcoming.ends_at > sqlc.arg(as_of)::timestamptz
        ORDER BY upcoming.starts_at, upcoming.id
        LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset)
    )
    UNION ALL
    (
        SELECT history.id, history.starts_at, history.ends_at, history.reason, history.cancelled_at
        FROM professional_schedule_blocks AS history
        WHERE sqlc.arg(include_history)::boolean
          AND history.establishment_id = p.establishment_id AND history.professional_id = p.user_id
          AND (history.cancelled_at IS NOT NULL OR history.ends_at <= sqlc.arg(as_of)::timestamptz)
        ORDER BY COALESCE(history.cancelled_at, history.ends_at) DESC, history.id DESC
        LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset)
    )
) AS b ON true
WHERE p.establishment_id = sqlc.arg(establishment_id) AND p.user_id = sqlc.arg(professional_id)
  AND u.role = 'professional'
ORDER BY CASE WHEN sqlc.arg(include_history)::boolean THEN COALESCE(b.cancelled_at, b.ends_at) END DESC,
         CASE WHEN sqlc.arg(include_history)::boolean THEN b.id END DESC,
         b.starts_at, b.id;

-- name: FindScheduleBlockByOperation :one
SELECT id, starts_at, ends_at, reason, cancelled_at
FROM professional_schedule_blocks
WHERE establishment_id = $1 AND professional_id = $2 AND created_by = $3 AND operation_key = $4;

-- name: InsertScheduleBlock :one
INSERT INTO professional_schedule_blocks (
    establishment_id, professional_id, starts_at, ends_at, reason, operation_key, created_by, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, starts_at, ends_at, reason, cancelled_at;
