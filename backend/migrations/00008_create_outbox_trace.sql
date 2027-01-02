-- +goose Up
ALTER TABLE outbox_events ADD COLUMN trace_parent text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE outbox_events DROP COLUMN trace_parent;