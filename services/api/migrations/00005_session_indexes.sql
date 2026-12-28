-- +goose Up
-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at
    ON sessions (expires_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_sessions_expires_at;
-- +goose StatementEnd
