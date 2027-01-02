-- +goose Up
-- Пары операций, про которые человек сказал «это разные». first_id всегда меньше second_id.
-- Ключей на transactions намеренно нет: при удалении аккаунта база проверяла бы их для каждой операции.
CREATE TABLE duplicate_ignores (
    user_id   BIGINT NOT NULL REFERENCES users (id),
    first_id  BIGINT NOT NULL,
    second_id BIGINT NOT NULL,
    PRIMARY KEY (user_id, first_id, second_id),
    CONSTRAINT duplicate_ignores_order CHECK (first_id < second_id)
);

-- +goose Down
DROP TABLE duplicate_ignores;
