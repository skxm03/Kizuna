-- +goose Up
-- +goose StatementBegin
ALTER TABLE sessions
    ADD COLUMN previous_token_hash VARCHAR(64),
    ADD COLUMN rotated_at TIMESTAMPTZ,
    ADD COLUMN revoked_at TIMESTAMPTZ,
    ADD COLUMN user_agent TEXT,
    ADD COLUMN ip_address INET,
    ADD COLUMN rotation_counter INT NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_previous_token_hash ON sessions(previous_token_hash)
    WHERE previous_token_hash IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_sessions_previous_token_hash;
DROP INDEX IF EXISTS idx_sessions_user_id;
ALTER TABLE sessions
    DROP COLUMN IF EXISTS rotation_counter,
    DROP COLUMN IF EXISTS ip_address,
    DROP COLUMN IF EXISTS user_agent,
    DROP COLUMN IF EXISTS revoked_at,
    DROP COLUMN IF EXISTS rotated_at,
    DROP COLUMN IF EXISTS previous_token_hash;
-- +goose StatementEnd

