-- +goose Up
-- Кто задал точку отсчёта: человек или выписка. Введённое человеком выписка не меняет.
ALTER TABLE accounts ADD COLUMN opening_source TEXT;
UPDATE accounts SET opening_source = 'manual' WHERE opening_date IS NOT NULL;
ALTER TABLE accounts
    ADD CONSTRAINT accounts_opening_source_pair CHECK ((opening_source IS NULL) = (opening_date IS NULL)),
    ADD CONSTRAINT accounts_opening_source_check CHECK (opening_source IN ('manual', 'statement'));

-- +goose Down
ALTER TABLE accounts DROP COLUMN opening_source;
