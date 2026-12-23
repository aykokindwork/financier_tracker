\set ON_ERROR_STOP on
BEGIN;
CREATE EXTENSION IF NOT EXISTS pgcrypto;

INSERT INTO users (email, password_hash)
SELECT format('seed%s@test.local', i), crypt('password123', gen_salt('bf'))
FROM generate_series(1, 10) i;

INSERT INTO accounts (user_id, name, currency)
SELECT u.id, a.name, a.currency
FROM users u CROSS JOIN (VALUES ('Card', 'KZT'), ('Savings', 'USD')) a(name, currency)
WHERE u.email LIKE 'seed%@test.local';

INSERT INTO categories (user_id, name, kind)
SELECT u.id, c.name, c.kind
FROM users u CROSS JOIN (VALUES ('Food', 'expense'), ('Transport', 'expense'),
                                ('Housing', 'expense'), ('Salary', 'income')) c(name, kind)
WHERE u.email LIKE 'seed%@test.local';

INSERT INTO transactions (user_id, account_id, category_id, kind, amount, occurred_at, description)
SELECT u.id, a.id, c.id, c.kind, 100 + g % 100000,
       timestamptz '2024-01-01 00:00+00' + random() * interval '1095 days', 'seed'
FROM users u
    CROSS JOIN LATERAL generate_series(1,
    CASE WHEN u.email = 'seed1@test.local' THEN 1000000 ELSE 222222 END) g
    JOIN accounts a ON a.user_id = u.id
    AND a.name = CASE WHEN g % 10 = 0 THEN 'Savings' ELSE 'Card' END
JOIN categories c ON c.user_id = u.id
       AND c.name = (ARRAY['Food', 'Transport', 'Housing', 'Salary'])[1 + g % 4]
WHERE u.email LIKE 'seed%@test.local';
COMMIT;

ANALYZE transactions; -- обновить статистику для планировщика