-- +goose Up
-- Правило пользователя: операции с этим названием относить к этой категории.
-- kind в ключе: одному человеку можно и отправлять деньги, и получать от него, категории разные.
CREATE TABLE category_rules (
                                user_id      BIGINT      NOT NULL REFERENCES users(id),
                                merchant_key TEXT        NOT NULL,
                                kind         TEXT        NOT NULL,
                                category_id  BIGINT      NOT NULL REFERENCES categories(id),
                                created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
                                PRIMARY KEY (user_id, merchant_key, kind),
                                CONSTRAINT category_rules_kind_check CHECK (kind IN ('income', 'expense')),
                                CONSTRAINT category_rules_key_not_blank CHECK (length(btrim(merchant_key)) > 0)
);

-- +goose Down
DROP TABLE category_rules;
