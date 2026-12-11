-- name: CreateProfessionalUser :one
INSERT INTO users (
    establishment_id, email, normalized_email, role, active, email_confirmed_at,
    credential_version, password_change_required, created_at, updated_at
)
VALUES ($1, $2, $3, 'professional', true, NULL, 1, true, $4, $4)
RETURNING id;

-- name: CreateProfessionalCredential :exec
INSERT INTO user_credentials (user_id, password_hash, created_at, updated_at)
VALUES ($1, $2, $3, $3);

-- name: CreateProfessionalProfile :exec
INSERT INTO professionals (user_id, establishment_id, name, created_at, updated_at)
VALUES ($1, $2, $3, $4, $4);

-- name: ListProfessionalsByEstablishment :many
SELECT p.user_id, p.name, u.email, u.active
FROM professionals AS p
JOIN users AS u ON u.id = p.user_id AND u.establishment_id = p.establishment_id
WHERE p.establishment_id = $1
  AND u.role = 'professional'
ORDER BY p.created_at DESC, p.user_id DESC
LIMIT $2 OFFSET $3;

-- name: GetProfessional :one
SELECT p.user_id, p.name, u.email, u.active
FROM professionals AS p
JOIN users AS u ON u.id = p.user_id AND u.establishment_id = p.establishment_id
WHERE p.user_id = $1 AND p.establishment_id = $2 AND u.role = 'professional';

-- name: CountProfessionalDeactivationImpact :one
SELECT (
    SELECT count(*) FROM appointments AS appointment
    WHERE appointment.establishment_id = professional.establishment_id
      AND appointment.professional_id = professional.user_id
      AND appointment.state = 'scheduled'
      AND appointment.starts_at > sqlc.arg(as_of)::timestamptz
) AS affected_count
FROM professionals AS professional
JOIN users AS account
  ON (account.id, account.establishment_id) = (professional.user_id, professional.establishment_id)
WHERE professional.user_id = sqlc.arg(user_id)
  AND professional.establishment_id = sqlc.arg(establishment_id)
  AND account.role = 'professional';

-- name: UpdateProfessionalName :one
WITH professional_user AS MATERIALIZED (
    SELECT u.id, u.establishment_id, u.email, u.active
    FROM users AS u
    WHERE u.id = $1 AND u.establishment_id = $2 AND u.role = 'professional'
    FOR UPDATE OF u
)
UPDATE professionals AS p
SET name = $3, updated_at = $4
FROM professional_user AS u
WHERE p.user_id = u.id AND p.establishment_id = u.establishment_id
RETURNING p.user_id, p.name, u.email, u.active;

-- name: LockProfessionalUser :one
SELECT u.active, u.credential_version
FROM users AS u
WHERE u.id = $1 AND u.establishment_id = $2 AND u.role = 'professional'
FOR UPDATE OF u;

-- name: DeactivateProfessionalUser :exec
UPDATE users
SET active = false, credential_version = credential_version + 1, updated_at = $3
WHERE id = $1 AND establishment_id = $2 AND role = 'professional' AND active = true;

-- name: ReactivateProfessionalUser :exec
UPDATE users
SET active = true, password_change_required = true,
    credential_version = credential_version + 1, updated_at = $3
WHERE id = $1 AND establishment_id = $2 AND role = 'professional' AND active = false;

-- name: ReplaceProfessionalCredential :execrows
UPDATE user_credentials
SET password_hash = $2, updated_at = $3
WHERE user_id = $1;

-- name: GetProfessionalCommission :one
SELECT p.commission_rate_basis_points, p.commission_amount_cents
FROM professionals AS p
JOIN users AS u ON u.id = p.user_id AND u.establishment_id = p.establishment_id
WHERE p.user_id = $1 AND p.establishment_id = $2 AND u.role = 'professional';

-- name: LockProfessionalCommission :one
SELECT p.commission_rate_basis_points, p.commission_amount_cents
FROM professionals AS p
JOIN users AS u ON u.id = p.user_id AND u.establishment_id = p.establishment_id
WHERE p.user_id = $1 AND p.establishment_id = $2 AND u.role = 'professional'
FOR NO KEY UPDATE OF p;

-- name: SetProfessionalCommission :one
UPDATE professionals
SET commission_rate_basis_points = sqlc.narg(commission_rate_basis_points),
    commission_amount_cents = sqlc.narg(commission_amount_cents)
WHERE user_id = sqlc.arg(user_id) AND establishment_id = sqlc.arg(establishment_id)
RETURNING commission_rate_basis_points, commission_amount_cents;
