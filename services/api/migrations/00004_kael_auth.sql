-- +goose Up
-- +goose StatementBegin
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS kael_sub VARCHAR(255);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_kael_sub
    ON users (kael_sub)
    WHERE kael_sub IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_users_kael_sub;
ALTER TABLE users
    DROP COLUMN IF EXISTS kael_sub;
-- +goose StatementEnd
