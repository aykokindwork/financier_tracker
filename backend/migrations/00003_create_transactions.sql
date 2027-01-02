-- +goose Up
CREATE TABLE transactions (
                              id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
                              user_id     BIGINT      NOT NULL REFERENCES users(id),
                              account_id  BIGINT      NOT NULL REFERENCES accounts(id),
                              category_id BIGINT      NOT NULL REFERENCES categories(id),
                              kind        TEXT        NOT NULL,
                              amount      BIGINT      NOT NULL,
                              occurred_at TIMESTAMPTZ NOT NULL,
                              description TEXT        NOT NULL DEFAULT '',
                              created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
                              CONSTRAINT transactions_amount_positive CHECK (amount > 0),
                              CONSTRAINT transactions_kind_check CHECK (kind IN ('income', 'expense'))
);

CREATE INDEX transactions_user_id_idx     ON transactions (user_id);
CREATE INDEX transactions_account_id_idx  ON transactions (account_id);
CREATE INDEX transactions_category_id_idx ON transactions (category_id);

-- +goose Down
DROP TABLE transactions;