-- +goose NO TRANSACTION
-- +goose Up
CREATE INDEX CONCURRENTLY transactions_user_occurred_idx
    ON transactions (user_id, occurred_at DESC, id DESC);
DROP INDEX CONCURRENTLY transactions_user_id_idx;

-- +goose Down
CREATE INDEX CONCURRENTLY transactions_user_id_idx ON transactions (user_id);
DROP INDEX CONCURRENTLY transactions_user_occurred_idx;