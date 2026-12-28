-- +goose Up
-- +goose StatementBegin
ALTER TABLE meetings
    ADD COLUMN IF NOT EXISTS scheduled_for TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS duration_minutes INT NOT NULL DEFAULT 60;

CREATE INDEX IF NOT EXISTS idx_meetings_scheduled_effective_time
    ON meetings (COALESCE(scheduled_for, created_at))
    WHERE status = 'scheduled';

DROP INDEX IF EXISTS idx_meetings_scheduled_created_at;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS idx_meetings_scheduled_created_at
    ON meetings (created_at)
    WHERE status = 'scheduled';

DROP INDEX IF EXISTS idx_meetings_scheduled_effective_time;
ALTER TABLE meetings
    DROP COLUMN IF EXISTS duration_minutes,
    DROP COLUMN IF EXISTS scheduled_for;
-- +goose StatementEnd
