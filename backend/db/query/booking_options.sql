-- name: ListActiveBookingPairs :many
SELECT service.id AS service_id, service.name AS service_name, service.price_cents, service.duration_minutes,
       professional.user_id AS professional_id, professional.name AS professional_name
FROM professional_services AS pair
JOIN services AS service ON (service.id, service.establishment_id) = (pair.service_id, pair.establishment_id)
JOIN professionals AS professional ON (professional.user_id, professional.establishment_id) = (pair.professional_id, pair.establishment_id)
JOIN users AS account ON (account.id, account.establishment_id) = (professional.user_id, professional.establishment_id)
WHERE pair.establishment_id = sqlc.arg(establishment_id)
  AND (sqlc.narg(professional_id)::uuid IS NULL OR pair.professional_id = sqlc.narg(professional_id))
  AND pair.active AND service.active AND account.active AND account.role = 'professional'
ORDER BY service.name, service.id, professional.name, professional.user_id;
