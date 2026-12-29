# Finance Tracker (backend)

Учебный бэкенд приложения для учёта личных финансов: счета, категории, транзакции.
Go, Gin, PostgreSQL + GORM, goose, docker-compose.

## Запуск
    cp .env.example .env
    make up
    make migrate-up
    make run

## Проверки
    make lint             # golangci-lint
    make check            # go vet + unit-тесты с -race (без БД)
    make test-integration # интеграционные тесты на настоящем Postgres (БД finance_test)
    make test-stress      # 20 повторов тестов на параллельные запросы

## API (кратко)
| Метод | Путь | Описание |
|---|---|---|
| POST | /auth/register, /auth/login | регистрация, JWT |
| GET/POST | /accounts, GET /accounts/:id | счета |
| GET/POST | /categories | категории (income/expense) |
| POST | /transactions | создание, обязателен заголовок Idempotency-Key |
| GET | /transactions, /transactions/:id | список (фильтры, limit/offset) и одна транзакция |

## Принятые решения
- **Деньги** хранятся целым числом в минимальных единицах (BIGINT), float нигде нет.
- **Ошибки**: единый тип `apperr.Error`, один middleware отвечает клиенту, внутренности не утекают.
- **Чужие данные**: `user_id` берётся только из токена, каждый запрос фильтруется по нему, чужой ресурс даёт 404.
- **Идемпотентность**: `Idempotency-Key` + уникальный индекс `(user_id, key)` и `INSERT ... ON CONFLICT DO NOTHING`;
  хеш тела запроса отличает повтор от «того же ключа с другими данными» (409).
  Проверено тестом на 10 одновременных запросов.

## Импорт CSV
`POST /transactions/import`, multipart-поле `file`, заголовки `Authorization` и `Idempotency-Key`.

Колонки: `occurred_at,account,category,amount,description`
- дата `YYYY-MM-DD` или RFC3339;
- счёт и категория по имени, должны существовать;
- сумма положительная, до 2 знаков после точки;
- описание до 500 символов.

```bash
curl -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: imp-1" \
  -F file=@testdata/import_sample.csv localhost:8080/transactions/import
```

Ответ 200: `total_rows`, `imported`, `duplicates`, `failed`, `errors` (до 100).
Плохие строки не останавливают импорт. Лимит запроса 20 МБ (`IMPORT_MAX_BYTES`), иначе 413.

## Повтор после сбоя
Импорт не атомарен: при ошибке или отмене вставленные пачки остаются.
Повтори тот же файл с тем же ключом, дублей не будет.

Ограничение: строка опознаётся по ключу и номеру строки. Если вставить или
удалить строку и загрузить с тем же ключом, сдвинутые строки дадут
`idempotency_key_reused`. Для изменённого файла нужен новый ключ, но тогда
уже загруженные строки вставятся повторно.

## Список и отчёт
`GET /transactions?limit=50` возвращает заголовок `X-Next-Cursor`, если страница полная.
Следующая страница: `?limit=50&cursor=<значение>`. `cursor` и `offset` вместе нельзя.

`GET /reports/categories?from=...&to=...` отдаёт суммы по категориям и валютам,
даты в RFC3339, обе необязательны.

## События и месячные суммы
1. Операция и событие пишутся в одной транзакции (таблица `outbox_events`).
2. Relay отправляет события в Kafka, топик `transactions.events`, ключ `user_id`.
3. Consumer `aggregates` обновляет `monthly_totals`, дубли отсекает по `processed_events`.

Пока Kafka недоступна, операции принимаются, события ждут в outbox.
Доставка at-least-once. Битые сообщения пропускаются с предупреждением в логе.
Опубликованные события из outbox не удаляются.

- `make kafka-read`: прочитать топик
- `make reconcile`: сверить суммы с операциями, пустой результат значит всё сходится

## Аудит-лог
Запрос → middleware → очередь в памяти → Kafka (`http.audit`) → consumer → MongoDB (`finance.audit`).

- У каждого запроса есть `request_id`, он возвращается в заголовке `X-Request-ID`.
- Секретные заголовки, query-параметры и поля JSON заменяются на `MASKED`.
- Тело пишется только для JSON до 4 КБ, ответы не пишутся.
- Записи хранятся 30 дней (TTL-индекс).

Поиск:
```bash
docker compose exec mongo mongosh finance --quiet --eval 'db.audit.find({_id:"<request_id>"})'
```

Ограничения: записи теряются при падении приложения, переполнении очереди
и недоступности Kafka. Запросы, завершившиеся паникой, не записываются.
Маскирование идёт по именам полей: номер карты в свободном тексте не скрывается.
MongoDB локально без пароля.

Интеграционным тестам нужны Postgres и Kafka и MongoDb(`make up`).

## Тестовые данные и замеры
`make seed` (один раз, около 3 млн строк), `make explain`. Цифры: [docs/perf.md](docs/perf.md).

## Курсы валют
`GET /rates?from=USD&to=KZT` берёт курс у внешнего сервиса (`RATES_URL`).
Для локальной проверки: `make fake-rates`, поломки включаются через
`curl -X POST "localhost:8090/mode?status=500"` или `?delay=5s`.

Защита: таймаут 2 с на попытку, до 3 попыток с backoff, circuit breaker
(5 неудач, пауза 10 с). Если курс получить не удалось, ответ 503.

## Телеметрия
| Что | Где |
|---|---|
| Метрики | Prometheus и Grafana (`docker-compose.yml`, сервер метрик на `:2112`) |
| Трейсы | Jaeger, http://localhost:16686 |
| Логи | Kibana, http://localhost:5601, индексы `finance-logs-*` |

Трейс проходит через outbox и Kafka: `traceparent` хранится в `outbox_events.trace_parent`.
В логе есть `trace_id`, по нему находится тот же запрос в Jaeger.
Тела, заголовки и query-параметры в лог запросов не пишутся.

## Отчёты
`GET /reports/categories?from=...&to=...` считает по операциям за любой период.
`GET /reports/monthly?month=2026-11` читает готовые суммы: быстрее, но может отставать.
Замеры: [docs/perf.md](docs/perf.md).
