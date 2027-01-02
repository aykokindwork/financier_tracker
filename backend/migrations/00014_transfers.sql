-- +goose Up
-- Перевод между своими счетами это одна операция, у которой указан второй счёт.
-- Для второго счёта она действует наоборот: расход с карты это приход на депозит.
ALTER TABLE transactions
    ADD COLUMN transfer_account_id BIGINT REFERENCES accounts(id),
    ADD CONSTRAINT transactions_transfer_other_account CHECK (transfer_account_id <> account_id);

CREATE INDEX transactions_transfer_balance_idx
    ON transactions (transfer_account_id, occurred_at) INCLUDE (kind, amount, deleted_at)
    WHERE transfer_account_id IS NOT NULL;

-- Движения денег по счетам, плюс это приход. Перевод даёт две строки, по одной на каждый счёт.
CREATE VIEW account_movements AS
SELECT user_id, account_id, occurred_at, CASE kind WHEN 'income' THEN amount ELSE -amount END AS amount
FROM transactions WHERE deleted_at IS NULL
UNION ALL
SELECT user_id, transfer_account_id, occurred_at, CASE kind WHEN 'income' THEN -amount ELSE amount END
FROM transactions WHERE deleted_at IS NULL AND transfer_account_id IS NOT NULL;

-- +goose Down
DROP VIEW account_movements;
ALTER TABLE transactions DROP COLUMN transfer_account_id;
