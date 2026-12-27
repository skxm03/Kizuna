-- +goose Up
-- +goose StatementBegin
ALTER TABLE meetings
    ADD COLUMN IF NOT EXISTS allow_screen_share BOOLEAN NOT NULL DEFAULT TRUE;

CREATE TABLE IF NOT EXISTS meeting_removals (
    meeting_id UUID NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    removed_by UUID NOT NULL,
    removed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (meeting_id, user_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS meeting_removals;
ALTER TABLE meetings
    DROP COLUMN IF EXISTS allow_screen_share;
-- +goose StatementEnd
