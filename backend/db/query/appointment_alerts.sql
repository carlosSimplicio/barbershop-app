-- name: ListOperationalAgendaAlerts :many
WITH expired_boundary AS (
    SELECT LEAST(
        (SELECT trial.ends_at FROM establishment_trials AS trial
         WHERE trial.establishment_id = sqlc.arg(establishment_id) AND trial.ends_at <= sqlc.arg(as_of)::timestamptz),
        (SELECT min(period.ends_at) FROM subscription_periods AS period
         WHERE period.establishment_id = sqlc.arg(establishment_id) AND period.ends_at <= sqlc.arg(as_of)::timestamptz)
    ) AS starts_at
    WHERE sqlc.arg(include_expired)::boolean AND EXISTS (
        SELECT 1 FROM subscription_periods AS period
        WHERE period.establishment_id = sqlc.arg(establishment_id)
          AND tstzrange(period.starts_at, period.ends_at, '[)') @> sqlc.arg(as_of)::timestamptz
    )
), candidates AS (
    SELECT appointment.id, appointment.establishment_id, appointment.starts_at, false AS access_expired
    FROM appointments AS appointment
    JOIN users AS account
      ON (account.id, account.establishment_id) = (appointment.professional_id, appointment.establishment_id)
    JOIN services AS service
      ON (service.id, service.establishment_id) = (appointment.service_id, appointment.establishment_id)
    WHERE appointment.establishment_id = sqlc.arg(establishment_id)
      AND appointment.state = 'scheduled'
      AND appointment.starts_at > sqlc.arg(as_of)::timestamptz
      AND (NOT service.active OR NOT account.active)
    UNION ALL
    SELECT appointment.id, appointment.establishment_id, appointment.starts_at, true
    FROM appointments AS appointment
    CROSS JOIN expired_boundary AS boundary
    WHERE appointment.establishment_id = sqlc.arg(establishment_id)
      AND appointment.state = 'scheduled'
      AND appointment.starts_at >= boundary.starts_at AND appointment.starts_at < sqlc.arg(as_of)::timestamptz
      AND NOT EXISTS (
          SELECT 1 FROM establishment_trials AS trial
          WHERE trial.establishment_id = appointment.establishment_id
            AND trial.starts_at <= appointment.starts_at AND appointment.starts_at < trial.ends_at
      )
      AND NOT EXISTS (
          SELECT 1 FROM subscription_periods AS period
          WHERE period.establishment_id = appointment.establishment_id
            AND tstzrange(period.starts_at, period.ends_at, '[)') @> appointment.starts_at
      )
), affected AS (
    SELECT id, establishment_id, starts_at, access_expired
    FROM candidates
    ORDER BY starts_at, id
    LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset)
)
SELECT appointment.id, appointment.professional_id, professional.name AS professional_name,
       appointment.service_id, service.name AS service_name, client.name AS client_name,
       appointment.starts_at, appointment.ends_at, appointment.state, appointment.schedule_version, appointment.price_cents,
       NOT service.active AS service_inactive, NOT account.active AS professional_inactive, affected.access_expired
FROM affected
JOIN appointments AS appointment ON (appointment.id, appointment.establishment_id) = (affected.id, affected.establishment_id)
JOIN professionals AS professional
  ON (professional.user_id, professional.establishment_id) = (appointment.professional_id, appointment.establishment_id)
JOIN users AS account ON (account.id, account.establishment_id) = (appointment.professional_id, appointment.establishment_id)
JOIN services AS service ON (service.id, service.establishment_id) = (appointment.service_id, appointment.establishment_id)
JOIN clients AS client ON (client.id, client.establishment_id) = (appointment.client_id, appointment.establishment_id)
ORDER BY affected.starts_at, affected.id;
