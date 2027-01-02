\set ON_ERROR_STOP on
SELECT id AS heavy FROM users WHERE email = 'seed1@test.local' \gset
SELECT id AS light FROM users WHERE email = 'seed2@test.local' \gset

\echo '=== Q1 seed1: первая страница'
EXPLAIN (ANALYZE, BUFFERS)
SELECT * FROM transactions WHERE user_id = :heavy
ORDER BY occurred_at DESC, id DESC LIMIT 50;

\echo '=== Q2 seed1: дальняя страница'
EXPLAIN (ANALYZE, BUFFERS)
SELECT * FROM transactions WHERE user_id = :heavy
ORDER BY occurred_at DESC, id DESC LIMIT 50 OFFSET 900000;

\echo '=== Q3 seed1: отчет за месяц'
EXPLAIN (ANALYZE, BUFFERS)
SELECT t.category_id, c.name, t.kind, a.currency, SUM(t.amount)::bigint AS total, COUNT(*)
FROM transactions t
         JOIN accounts a ON a.id = t.account_id
         JOIN categories c ON c.id = t.category_id
WHERE t.user_id = :heavy
  AND t.occurred_at >= '2025-01-01T00:00:00Z' AND t.occurred_at <= '2025-01-31T23:59:59Z'
GROUP BY t.category_id, c.name, t.kind, a.currency
ORDER BY a.currency, t.kind, total DESC, t.category_id;

\echo '=== Q4 seed2: первая страница'
EXPLAIN (ANALYZE, BUFFERS)
SELECT * FROM transactions WHERE user_id = :light
ORDER BY occurred_at DESC, id DESC LIMIT 50;

SELECT occurred_at AS c_at, id AS c_id FROM transactions WHERE user_id = :heavy
ORDER BY occurred_at DESC, id DESC LIMIT 1 OFFSET 899999 \gset

\echo '=== Q5 seed1: та же дальняя страница через keyset'
EXPLAIN (ANALYZE, BUFFERS)
SELECT * FROM transactions WHERE user_id = :heavy AND (occurred_at, id) < (:'c_at', :c_id)
ORDER BY occurred_at DESC, id DESC LIMIT 50;