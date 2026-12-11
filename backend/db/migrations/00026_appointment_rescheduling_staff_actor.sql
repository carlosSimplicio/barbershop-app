-- +goose Up
ALTER TABLE appointment_reschedule_revisions
    ADD COLUMN changed_by uuid,
    ADD CONSTRAINT appointment_reschedule_revisions_staff_actor_fk FOREIGN KEY (changed_by, establishment_id)
        REFERENCES users (id, establishment_id) ON DELETE RESTRICT;

-- +goose Down
LOCK TABLE appointment_reschedule_revisions IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM appointment_reschedule_revisions WHERE changed_by IS NOT NULL) THEN
        RAISE EXCEPTION 'cannot roll back while staff appointment reschedule revisions exist';
    END IF;
END;
$$;
-- +goose StatementEnd
ALTER TABLE appointment_reschedule_revisions
    DROP CONSTRAINT appointment_reschedule_revisions_staff_actor_fk,
    DROP COLUMN changed_by;
