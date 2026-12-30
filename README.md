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

## Импорт выписки Kaspi Gold
`POST /transactions/import/kaspi?dry_run=true|false`, multipart: `file` (PDF на русском, казахском или английском) и `account_id` (свой счёт в KZT).

```bash
curl -H "Authorization: Bearer $TOKEN" -F account_id=1 -F file=@statement.pdf \
  "localhost:8080/transactions/import/kaspi?dry_run=true"
```

`dry_run=true` ничего не пишет и возвращает `total_rows`, `pending`, `failed`, `errors` (до 100), `totals`, `operations`.
- `pending`: сколько сумм банк ещё не подтвердил. Их не сохраняем, но в сверке учитываем;
- `totals`: сверка с итогами из шапки выписки, `null`, если итогов нет;
- `operations[].category`: предложенная категория, `duplicate`: операция уже сохранена;
- `line`: номер строки в таблице операций. Времени в выписке нет, дата это полночь UTC.

`dry_run=false` сохраняет. Ответ как у CSV плюс `pending` и `uncategorized` (сохранены в «Без категории» или «Другие доходы»).
Если итоги не сошлись или их нет, не сохраняется ничего: 400 `kaspi_totals_mismatch`.

**Категория** выбирается по порядку: правило пользователя (`category_rules`), встроенный словарь (Magnum, KFC, Onay и другие),
вид операции (переводы, пополнения, наличные, возвраты), «Без категории» / «Другие доходы».
Недостающие категории создаются при сохранении, их имена всегда на русском. Словарь лежит в `internal/service/kaspi_category.go`.
Если имя из словаря занято категорией другого вида, берётся категория по умолчанию.

Поправить категорию (только на категорию того же вида, доход или расход):
```bash
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"category_id": 5, "remember": true}' localhost:8080/transactions/42
```
`remember: true` запоминает правило для этого названия. Оно действует на следующие импорты выписок,
старые операции не меняются. Для доходов и расходов правила отдельные.

**Повторная загрузка** безопасна, в том числе на другом языке, `Idempotency-Key` не нужен. Ключ операции: счёт, дата, сумма со знаком, вид
и порядковый номер среди одинаковых. Повтор остаётся дублем и после смены категории.

Ограничения:
- правило для названия, которое Kaspi переводит («Зарплата» / `Salary` / «Жалақы»), действует только на этом языке;
- одна выписка, загруженная на два разных счёта, сохранится дважды;
- операция, добавленная вручную или через CSV, с выпиской не сопоставляется;
- если банк подтвердит одну из двух равных покупок за день позже, их описания могут перепутаться, суммы верны.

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

События: `transaction.created` прибавляет сумму, `transaction.category_changed` вычитает её из старой категории
и прибавляет к новой. Незнакомый тип пропускается с предупреждением в логе.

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
Внутри импорта есть спаны `kaspi.parse`, `kaspi.classify` и `import.insert_batch` (последний и у CSV), в атрибутах только количества.
Медленные и упавшие SQL-запросы пишутся в консоль без значений.
В логе есть `trace_id`, по нему находится тот же запрос в Jaeger.
Тела, заголовки и query-параметры в лог запросов не пишутся.

## Отчёты
`GET /reports/categories?from=...&to=...` считает по операциям за любой период.
`GET /reports/monthly?month=2026-11` читает готовые суммы: быстрее, но может отставать.
Замеры: [docs/perf.md](docs/perf.md).
