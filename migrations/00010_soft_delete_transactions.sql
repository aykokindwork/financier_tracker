-- +goose Up
-- Удалённая операция остаётся в таблице: по её idempotency_key импорт узнаёт повтор и не создаёт её снова.
ALTER TABLE transactions ADD COLUMN deleted_at TIMESTAMPTZ;

-- +goose Down
-- Без колонки удалённые операции снова стали бы видны.
DELETE FROM transactions WHERE deleted_at IS NOT NULL;
ALTER TABLE transactions DROP COLUMN deleted_at;
