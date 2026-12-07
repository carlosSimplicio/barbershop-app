-- name: ListProfessionalScheduleBlocks :many
-- Keep block payloads out of the candidate sorts and offset pagination.
SELECT e.time_zone, b.id, b.starts_at, b.ends_at, b.reason, b.cancelled_at
FROM professionals AS p
JOIN users AS u ON (u.id, u.establishment_id) = (p.user_id, p.establishment_id)
JOIN establishments AS e ON e.id = p.establishment_id
LEFT JOIN LATERAL (
    SELECT candidates.id, candidates.starts_at, candidates.history_at
    FROM (
        (
            SELECT future.id, future.starts_at, NULL::timestamptz AS history_at
            FROM professional_schedule_blocks AS future
            WHERE NOT sqlc.arg(include_history)::boolean
              AND future.establishment_id = p.establishment_id AND future.professional_id = p.user_id
              AND future.cancelled_at IS NULL AND future.starts_at > sqlc.arg(as_of)::timestamptz
              AND (future.starts_at, future.id) > (sqlc.arg(cursor_time)::timestamptz, sqlc.arg(cursor_id)::uuid)
            ORDER BY future.starts_at, future.id
            LIMIT sqlc.arg(candidate_limit)::bigint
        )
        UNION ALL
        (
            SELECT ongoing.id, ongoing.starts_at, NULL::timestamptz AS history_at
            FROM (
                SELECT active.id, active.starts_at
                FROM professional_schedule_blocks AS active
                WHERE NOT sqlc.arg(include_history)::boolean
                  AND active.establishment_id = p.establishment_id AND active.professional_id = p.user_id
                  AND active.cancelled_at IS NULL
                  AND tstzrange(active.starts_at, active.ends_at, '[)') @> sqlc.arg(as_of)::timestamptz
                  AND (active.starts_at, active.id) > (sqlc.arg(cursor_time)::timestamptz, sqlc.arg(cursor_id)::uuid)
                -- Keep ordering outside this scan so it does not favor the
                -- start index and pull expired intervals into the scan.
                OFFSET 0
            ) AS ongoing
            ORDER BY ongoing.starts_at, ongoing.id
            LIMIT sqlc.arg(candidate_limit)::bigint
        )
        UNION ALL
        (
            SELECT cancelled.id, cancelled.starts_at, cancelled.cancelled_at AS history_at
            FROM professional_schedule_blocks AS cancelled
            WHERE sqlc.arg(include_history)::boolean
              AND cancelled.establishment_id = p.establishment_id AND cancelled.professional_id = p.user_id
              AND cancelled.cancelled_at IS NOT NULL
              AND (cancelled.cancelled_at, cancelled.id) < (sqlc.arg(cursor_time)::timestamptz, sqlc.arg(cursor_id)::uuid)
            ORDER BY cancelled.cancelled_at DESC, cancelled.id DESC
            LIMIT sqlc.arg(candidate_limit)::bigint
        )
        UNION ALL
        (
            SELECT ended.id, ended.starts_at, ended.ends_at AS history_at
            FROM professional_schedule_blocks AS ended
            WHERE sqlc.arg(include_history)::boolean
              AND ended.establishment_id = p.establishment_id AND ended.professional_id = p.user_id
              AND ended.cancelled_at IS NULL
              -- Seek from the earlier of the cursor and the inclusive as_of cutoff.
              AND (ended.ends_at, ended.id) < (
                  LEAST(sqlc.arg(cursor_time)::timestamptz, sqlc.arg(as_of)::timestamptz + INTERVAL '1 microsecond'),
                  CASE WHEN sqlc.arg(cursor_time)::timestamptz <= sqlc.arg(as_of)::timestamptz
                       THEN sqlc.arg(cursor_id)::uuid ELSE '00000000-0000-0000-0000-000000000000'::uuid END
              )
            ORDER BY ended.ends_at DESC, ended.id DESC
            LIMIT sqlc.arg(candidate_limit)::bigint
        )
    ) AS candidates
    ORDER BY candidates.history_at DESC,
             CASE WHEN sqlc.arg(include_history)::boolean THEN candidates.id END DESC,
             candidates.starts_at, candidates.id
    LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset)
) AS page ON true
LEFT JOIN professional_schedule_blocks AS b
    ON b.id = page.id AND b.establishment_id = p.establishment_id AND b.professional_id = p.user_id
WHERE p.establishment_id = sqlc.arg(establishment_id) AND p.user_id = sqlc.arg(professional_id)
  AND u.role = 'professional'
ORDER BY page.history_at DESC,
         CASE WHEN sqlc.arg(include_history)::boolean THEN page.id END DESC,
         page.starts_at, page.id;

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
SELECT b.id, b.starts_at, b.ends_at, b.reason, b.cancelled_at, b.revision_number, e.time_zone
FROM professional_schedule_blocks AS b
JOIN establishments AS e ON e.id = b.establishment_id
WHERE b.establishment_id = $1 AND b.professional_id = $2 AND b.id = $3
FOR UPDATE OF b FOR SHARE OF e;

-- name: UpdateScheduleBlock :one
UPDATE professional_schedule_blocks
SET starts_at = $4, ends_at = $5, reason = $6, revision_number = revision_number + 1
WHERE establishment_id = $1 AND professional_id = $2 AND id = $3
RETURNING id, starts_at, ends_at, reason, cancelled_at;

-- name: InsertScheduleBlockRevision :exec
INSERT INTO professional_schedule_block_revisions (
    establishment_id, block_id, changed_by, changed_at,
    previous_starts_at, previous_ends_at, previous_reason, starts_at, ends_at, reason,
    impact_reference, impact_request_digest
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, sqlc.narg(impact_reference), sqlc.narg(impact_request_digest));

-- name: GetScheduleBlockEditConfirmation :one
SELECT impact_request_digest
FROM professional_schedule_block_revisions
WHERE establishment_id = $1 AND block_id = $2 AND changed_by = $3 AND impact_reference = $4;

-- name: CancelScheduleBlock :one
UPDATE professional_schedule_blocks
SET cancelled_at = $4, cancelled_by = $5
WHERE establishment_id = $1 AND professional_id = $2 AND id = $3
RETURNING id, starts_at, ends_at, reason, cancelled_at;
