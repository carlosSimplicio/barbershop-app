-- +goose Up
ALTER TABLE auth_login_attempts
    DROP CONSTRAINT auth_login_attempts_dimension_check,
    ADD CONSTRAINT auth_login_attempts_dimension_check
        CHECK (dimension IN ('ip', 'email') OR (dimension = 'phone' AND scope = 'public-appointment-lookup'));

-- +goose Down
ALTER TABLE auth_login_attempts
    DROP CONSTRAINT auth_login_attempts_dimension_check,
    ADD CONSTRAINT auth_login_attempts_dimension_check
        CHECK (dimension IN ('ip', 'email'));
