-- +goose Up
LOCK TABLE transactions IN SHARE MODE;

CREATE TABLE processed_events (
                                  event_id     BIGINT PRIMARY KEY,
                                  processed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE monthly_totals (
                                user_id BIGINT NOT NULL, month DATE NOT NULL, category_id BIGINT NOT NULL,
                                currency TEXT NOT NULL, total BIGINT NOT NULL, count BIGINT NOT NULL,
                                PRIMARY KEY (user_id, month, category_id, currency)
);
INSERT INTO monthly_totals
SELECT t.user_id, date_trunc('month', t.occurred_at AT TIME ZONE 'UTC')::date,
    t.category_id, a.currency, SUM(t.amount), COUNT(*)
FROM transactions t JOIN accounts a ON a.id = t.account_id
GROUP BY 1, 2, 3, 4;

INSERT INTO processed_events (event_id) SELECT id FROM outbox_events;

-- +goose Down
DROP TABLE monthly_totals;
DROP TABLE processed_events;