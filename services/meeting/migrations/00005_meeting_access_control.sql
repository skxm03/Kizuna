-- +goose Up
-- +goose StatementBegin
ALTER TABLE meetings
    ADD COLUMN IF NOT EXISTS access_mode VARCHAR(20) NOT NULL DEFAULT 'open';

CREATE TABLE IF NOT EXISTS meeting_join_requests (
    meeting_id UUID NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    display_name VARCHAR(80) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    decided_by UUID,
    decided_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (meeting_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_meeting_join_requests_pending
    ON meeting_join_requests (meeting_id, created_at ASC)
    WHERE status = 'pending';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_meeting_join_requests_pending;
DROP TABLE IF EXISTS meeting_join_requests;
ALTER TABLE meetings
    DROP COLUMN IF EXISTS access_mode;
-- +goose StatementEnd
