-- +goose Up
-- +goose StatementBegin
ALTER TABLE meetings
    ADD COLUMN IF NOT EXISTS empty_since TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_meetings_active_empty_since
    ON meetings (empty_since)
    WHERE status = 'active' AND empty_since IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_meetings_scheduled_created_at
    ON meetings (created_at)
    WHERE status = 'scheduled';

CREATE TABLE IF NOT EXISTS webhook_events (
    event_id VARCHAR(255) PRIMARY KEY,
    event_type VARCHAR(100) NOT NULL,
    room_name VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_webhook_events_created_at
    ON webhook_events (created_at);

CREATE INDEX IF NOT EXISTS idx_participants_meeting_user_open
    ON participants (meeting_id, user_id)
    WHERE left_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_participants_user_id
    ON participants (user_id);

CREATE INDEX IF NOT EXISTS idx_meetings_host_created_at
    ON meetings (host_id, created_at DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_webhook_events_created_at;
DROP TABLE IF EXISTS webhook_events;
DROP INDEX IF EXISTS idx_meetings_scheduled_created_at;
DROP INDEX IF EXISTS idx_meetings_active_empty_since;
ALTER TABLE meetings
    DROP COLUMN IF EXISTS empty_since;
-- +goose StatementEnd
