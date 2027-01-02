-- +goose Up
-- Удалённые счёт и категория остаются в таблице: на них ссылаются удалённые операции,
-- а по счёту ещё не обработанные события узнают валюту.
ALTER TABLE accounts ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE categories ADD COLUMN deleted_at TIMESTAMPTZ;

-- Имя удалённого можно занять снова.
ALTER TABLE accounts DROP CONSTRAINT accounts_user_name_key;
ALTER TABLE categories DROP CONSTRAINT categories_user_name_key;
CREATE UNIQUE INDEX accounts_user_name_key ON accounts (user_id, name) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX categories_user_name_key ON categories (user_id, name) WHERE deleted_at IS NULL;

-- +goose Down
-- Удалённые снова станут видны. Номер в имени, чтобы оно не совпало с живым.
UPDATE accounts SET name = name || ' (удалён ' || id || ')' WHERE deleted_at IS NOT NULL;
UPDATE categories SET name = name || ' (удалена ' || id || ')' WHERE deleted_at IS NOT NULL;
DROP INDEX accounts_user_name_key;
DROP INDEX categories_user_name_key;
ALTER TABLE accounts ADD CONSTRAINT accounts_user_name_key UNIQUE (user_id, name);
ALTER TABLE categories ADD CONSTRAINT categories_user_name_key UNIQUE (user_id, name);
ALTER TABLE accounts DROP COLUMN deleted_at;
ALTER TABLE categories DROP COLUMN deleted_at;
