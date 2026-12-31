-- +goose NO TRANSACTION
-- +goose Up
-- В индексе есть всё для подсчёта баланса, саму таблицу читать не нужно. Прежний индекс он заменяет.
CREATE INDEX CONCURRENTLY transactions_account_balance_idx
    ON transactions (account_id, occurred_at) INCLUDE (kind, amount, deleted_at);
DROP INDEX CONCURRENTLY transactions_account_id_idx;

-- +goose Down
CREATE INDEX CONCURRENTLY transactions_account_id_idx ON transactions (account_id);
DROP INDEX CONCURRENTLY transactions_account_balance_idx;
