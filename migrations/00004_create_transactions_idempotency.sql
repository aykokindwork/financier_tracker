-- +goose Up
ALTER TABLE transactions
    ADD COLUMN idempotency_key TEXT,
    ADD COLUMN request_hash    TEXT,
    ADD CONSTRAINT transactions_idem_pair
        CHECK ((idempotency_key IS NULL) = (request_hash IS NULL)),
    ADD CONSTRAINT transactions_idem_key_len
        CHECK (idempotency_key IS NULL OR length(idempotency_key) BETWEEN 1 AND 255);

-- NULL в уникальном индексе Postgres считаются разными, поэтому старые строки
-- и записи без ключа не конфликтуют.
CREATE UNIQUE INDEX transactions_user_idempotency_key_uq
    ON transactions (user_id, idempotency_key);

-- +goose Down
DROP INDEX transactions_user_idempotency_key_uq;
ALTER TABLE transactions DROP COLUMN request_hash, DROP COLUMN idempotency_key;