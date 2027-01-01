-- +goose Up
-- Предупреждение: в этом месяце лимит превышен. Ключ не даёт записать второе за тот же месяц.
-- Лимит и расход такие, какими были в момент предупреждения. Убрали лимит: его предупреждения исчезают.
CREATE TABLE budget_alerts (
    category_id  BIGINT      NOT NULL REFERENCES budgets(category_id) ON DELETE CASCADE,
    month        DATE        NOT NULL,
    currency     CHAR(3)     NOT NULL,
    limit_amount BIGINT      NOT NULL,
    spent        BIGINT      NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (category_id, month)
);

-- +goose Down
DROP TABLE budget_alerts;
