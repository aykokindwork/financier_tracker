-- +goose Up
-- Лимит расходов на категорию в месяц. Одна категория, один лимит. Владелец записан в самой категории.
CREATE TABLE budgets (
    category_id BIGINT      PRIMARY KEY REFERENCES categories(id),
    currency    CHAR(3)     NOT NULL,
    amount      BIGINT      NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT budgets_amount_positive CHECK (amount > 0),
    CONSTRAINT budgets_currency_fmt CHECK (currency ~ '^[A-Z]{3}$')
);

-- +goose Down
DROP TABLE budgets;
