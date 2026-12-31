-- +goose Up
-- Точка отсчёта баланса: сколько было на счёте в конце дня opening_date (UTC).
ALTER TABLE accounts
    ADD COLUMN opening_amount BIGINT,
    ADD COLUMN opening_date   DATE,
    ADD CONSTRAINT accounts_opening_pair CHECK ((opening_amount IS NULL) = (opening_date IS NULL));

-- +goose Down
ALTER TABLE accounts DROP COLUMN opening_amount, DROP COLUMN opening_date;
