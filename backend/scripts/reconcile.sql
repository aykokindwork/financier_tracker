SELECT * FROM (
                  SELECT t.user_id, date_trunc('month', t.occurred_at AT TIME ZONE 'UTC')::date AS month,
           t.category_id, a.currency, SUM(t.amount)::bigint AS total, COUNT(*) AS count
                  FROM transactions t JOIN accounts a ON a.id = t.account_id
                  WHERE t.deleted_at IS NULL AND t.transfer_account_id IS NULL
                  GROUP BY 1, 2, 3, 4
              ) s
                  FULL JOIN monthly_totals m USING (user_id, month, category_id, currency)
WHERE s.total IS DISTINCT FROM m.total OR s.count IS DISTINCT FROM m.count;