-- +goose Up
-- Храним только хеши. Предыдущий нужен на случай, если ответ с новым токеном не дошёл до клиента.
ALTER TABLE sessions
    ADD COLUMN refresh_hash      BYTEA,
    ADD COLUMN prev_refresh_hash BYTEA,
    ADD COLUMN refreshed_at      TIMESTAMPTZ;

-- +goose Down
ALTER TABLE sessions
    DROP COLUMN refresh_hash,
    DROP COLUMN prev_refresh_hash,
    DROP COLUMN refreshed_at;
