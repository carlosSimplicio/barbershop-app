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
          AND (upcoming.starts_at, upcoming.id) > (sqlc.arg(cursor_time)::timestamptz, sqlc.arg(cursor_id)::uuid)
        ORDER BY upcoming.starts_at, upcoming.id
        LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset)
    )
    UNION ALL
    (
        SELECT history.id, history.starts_at, history.ends_at, history.reason, history.cancelled_at
        FROM (
            SELECT cancelled.id, cancelled.starts_at, cancelled.ends_at, cancelled.reason, cancelled.cancelled_at,
                   cancelled.cancelled_at AS history_at
            FROM professional_schedule_blocks AS cancelled
            WHERE sqlc.arg(include_history)::boolean
              AND cancelled.establishment_id = p.establishment_id AND cancelled.professional_id = p.user_id
              AND cancelled.cancelled_at IS NOT NULL
              AND (cancelled.cancelled_at, cancelled.id) < (sqlc.arg(cursor_time)::timestamptz, sqlc.arg(cursor_id)::uuid)
            UNION ALL
            SELECT ended.id, ended.starts_at, ended.ends_at, ended.reason, ended.cancelled_at,
                   ended.ends_at AS history_at
            FROM professional_schedule_blocks AS ended
            WHERE sqlc.arg(include_history)::boolean
              AND ended.establishment_id = p.establishment_id AND ended.professional_id = p.user_id
              AND ended.cancelled_at IS NULL
              -- Use one index bound so the scan starts at the earlier of the
              -- cursor and the inclusive, microsecond-precision as_of cutoff.
              AND (ended.ends_at, ended.id) < (
                  LEAST(sqlc.arg(cursor_time)::timestamptz, sqlc.arg(as_of)::timestamptz + INTERVAL '1 microsecond'),
                  CASE WHEN sqlc.arg(cursor_time)::timestamptz <= sqlc.arg(as_of)::timestamptz
                       THEN sqlc.arg(cursor_id)::uuid ELSE '00000000-0000-0000-0000-000000000000'::uuid END
              )
        ) AS history
        ORDER BY history.history_at DESC, history.id DESC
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

-- name: LockScheduleBlock :one
SELECT b.id, b.starts_at, b.ends_at, b.reason, b.cancelled_at, e.time_zone
FROM professional_schedule_blocks AS b
JOIN establishments AS e ON e.id = b.establishment_id
WHERE b.establishment_id = $1 AND b.professional_id = $2 AND b.id = $3
FOR UPDATE OF b FOR SHARE OF e;

-- name: UpdateScheduleBlock :one
UPDATE professional_schedule_blocks
SET starts_at = $4, ends_at = $5, reason = $6
WHERE establishment_id = $1 AND professional_id = $2 AND id = $3
RETURNING id, starts_at, ends_at, reason, cancelled_at;

-- name: InsertScheduleBlockRevision :exec
INSERT INTO professional_schedule_block_revisions (
    establishment_id, block_id, changed_by, changed_at,
    previous_starts_at, previous_ends_at, previous_reason, starts_at, ends_at, reason
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: CancelScheduleBlock :one
UPDATE professional_schedule_blocks
SET cancelled_at = $4, cancelled_by = $5
WHERE establishment_id = $1 AND professional_id = $2 AND id = $3
RETURNING id, starts_at, ends_at, reason, cancelled_at;
