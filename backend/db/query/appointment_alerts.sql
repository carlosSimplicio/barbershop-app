-- name: ListOperationalAgendaAlerts :many
SELECT affected.id, affected.professional_id, affected.professional_name,
       affected.service_id, affected.service_name, client.name AS client_name,
       affected.starts_at, affected.ends_at, affected.state, affected.schedule_version, affected.price_cents,
       affected.service_inactive, affected.professional_inactive
FROM (
    SELECT appointment.id, appointment.establishment_id, appointment.client_id,
           appointment.professional_id, professional.name AS professional_name,
           appointment.service_id, service.name AS service_name,
           appointment.starts_at, appointment.ends_at, appointment.state, appointment.schedule_version,
           appointment.price_cents,
           NOT service.active AS service_inactive, NOT account.active AS professional_inactive
    FROM appointments AS appointment
    JOIN professionals AS professional
      ON (professional.user_id, professional.establishment_id) = (appointment.professional_id, appointment.establishment_id)
    JOIN users AS account
      ON (account.id, account.establishment_id) = (professional.user_id, professional.establishment_id)
    JOIN services AS service
      ON (service.id, service.establishment_id) = (appointment.service_id, appointment.establishment_id)
    WHERE appointment.establishment_id = sqlc.arg(establishment_id)
      AND appointment.state = 'scheduled'
      AND appointment.starts_at > sqlc.arg(as_of)::timestamptz
      AND (NOT service.active OR NOT account.active)
    ORDER BY appointment.starts_at, appointment.id
    LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset)
) AS affected
JOIN clients AS client ON (client.id, client.establishment_id) = (affected.client_id, affected.establishment_id)
ORDER BY affected.starts_at, affected.id;
