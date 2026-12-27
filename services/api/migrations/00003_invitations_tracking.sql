-- +goose Up
-- +goose StatementBegin
ALTER TABLE invitations
    ADD COLUMN IF NOT EXISTS room_name VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS meeting_title VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS token_hash VARCHAR(64),
    ADD COLUMN IF NOT EXISTS sent_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS accepted_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS accepted_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '7 days'),
    ADD COLUMN IF NOT EXISTS last_error TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

CREATE UNIQUE INDEX IF NOT EXISTS idx_invitations_token_hash
    ON invitations (token_hash)
    WHERE token_hash IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_invitations_meeting_email_active
    ON invitations (meeting_id, LOWER(email))
    WHERE status <> 'revoked';

CREATE INDEX IF NOT EXISTS idx_invitations_meeting_created_at
    ON invitations (meeting_id, created_at DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_invitations_meeting_created_at;
DROP INDEX IF EXISTS idx_invitations_meeting_email_active;
DROP INDEX IF EXISTS idx_invitations_token_hash;
ALTER TABLE invitations
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS last_error,
    DROP COLUMN IF EXISTS expires_at,
    DROP COLUMN IF EXISTS revoked_at,
    DROP COLUMN IF EXISTS accepted_by_user_id,
    DROP COLUMN IF EXISTS accepted_at,
    DROP COLUMN IF EXISTS sent_at,
    DROP COLUMN IF EXISTS token_hash,
    DROP COLUMN IF EXISTS meeting_title,
    DROP COLUMN IF EXISTS room_name;
-- +goose StatementEnd
