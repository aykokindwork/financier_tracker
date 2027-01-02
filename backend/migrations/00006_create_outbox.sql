-- +goose Up
CREATE TABLE outbox_events (
                               id           BIGSERIAL PRIMARY KEY,
                               event_type   TEXT        NOT NULL,
                               user_id      BIGINT      NOT NULL,
                               payload      JSONB       NOT NULL,
                               created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
                               published_at TIMESTAMPTZ
);
CREATE INDEX outbox_events_unpublished_idx ON outbox_events (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE outbox_events;