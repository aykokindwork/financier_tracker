-- +goose Up
CREATE TABLE accounts (
                          id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
                          user_id    BIGINT      NOT NULL REFERENCES users(id),
                          name       TEXT        NOT NULL,
                          currency   CHAR(3)     NOT NULL,
                          created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
                          CONSTRAINT accounts_user_name_key UNIQUE (user_id, name),
                          CONSTRAINT accounts_name_not_blank CHECK (length(btrim(name)) > 0),
                          CONSTRAINT accounts_currency_fmt CHECK (currency ~ '^[A-Z]{3}$')
    );

CREATE TABLE categories (
                            id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
                            user_id    BIGINT      NOT NULL REFERENCES users(id),
                            name       TEXT        NOT NULL,
                            kind       TEXT        NOT NULL,
                            created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
                            CONSTRAINT categories_user_name_key UNIQUE (user_id, name),
                            CONSTRAINT categories_name_not_blank CHECK (length(btrim(name)) > 0),
                            CONSTRAINT categories_kind_check CHECK (kind IN ('income', 'expense'))
);

-- +goose Down
DROP TABLE categories;
DROP TABLE accounts;