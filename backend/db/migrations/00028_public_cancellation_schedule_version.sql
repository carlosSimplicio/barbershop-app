-- +goose Up
ALTER TABLE appointment_state_changes ADD COLUMN public_schedule_version bigint;

-- Before owner corrections, an appointment could not leave the publicly canceled state.
UPDATE appointment_state_changes AS history
SET public_schedule_version = appointment.schedule_version
FROM appointments AS appointment
WHERE (appointment.id, appointment.establishment_id) = (history.appointment_id, history.establishment_id)
  AND history.client_id IS NOT NULL;

-- Deploy applies migrations while the previous backend can still record cancellations.
-- +goose StatementBegin
CREATE FUNCTION assign_legacy_public_cancellation_version() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    SELECT appointment.schedule_version INTO NEW.public_schedule_version
    FROM appointments AS appointment
    WHERE (appointment.id, appointment.establishment_id, appointment.client_id) =
          (NEW.appointment_id, NEW.establishment_id, NEW.client_id);
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER appointment_state_changes_public_version_fallback
    BEFORE INSERT ON appointment_state_changes
    FOR EACH ROW WHEN (NEW.client_id IS NOT NULL AND NEW.public_schedule_version IS NULL)
    EXECUTE FUNCTION assign_legacy_public_cancellation_version();

ALTER TABLE appointment_state_changes ADD CONSTRAINT appointment_state_changes_public_version CHECK (
    (client_id IS NULL AND public_schedule_version IS NULL)
    OR (client_id IS NOT NULL AND public_schedule_version IS NOT NULL AND public_schedule_version >= 0)
);

DROP INDEX appointment_state_changes_public_cancellation_idx;
CREATE UNIQUE INDEX appointment_state_changes_public_cancellation_idx
    ON appointment_state_changes (establishment_id, appointment_id, client_id, public_schedule_version)
    WHERE client_id IS NOT NULL;

-- +goose Down
LOCK TABLE appointment_state_changes IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    -- Without versions, an older client cancellation could be mistaken for a later staff action.
    IF EXISTS (SELECT 1 FROM appointment_state_changes WHERE previous_schedule_version IS NOT NULL
        AND previous_state IN ('canceled', 'no_show')) THEN
        RAISE EXCEPTION 'cannot roll back public cancellation versions while owner state corrections exist';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP INDEX appointment_state_changes_public_cancellation_idx;
CREATE INDEX appointment_state_changes_public_cancellation_idx
    ON appointment_state_changes (establishment_id, appointment_id, client_id)
    WHERE client_id IS NOT NULL;
DROP TRIGGER appointment_state_changes_public_version_fallback ON appointment_state_changes;
DROP FUNCTION assign_legacy_public_cancellation_version();
ALTER TABLE appointment_state_changes
    DROP CONSTRAINT appointment_state_changes_public_version,
    DROP COLUMN public_schedule_version;
