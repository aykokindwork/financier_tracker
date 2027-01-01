# finance-tracker: что есть, архитектура, что осталось

Состояние ветки `dev` на 29.12.2026 (коммит `dced87d`). Код просмотрен выборочно, не запускался.

## Что уже есть

| Область | Сделано |
|---|---|
| Пользователи | регистрация, логин, выход, смена и сброс пароля, удаление аккаунта, JWT (15 минут) с сессией в базе, refresh-токены, bcrypt, доступ только к своим данным |
| Счета и категории | создание, список; счёт по id |
| Транзакции | создание с `Idempotency-Key`, по id, список с фильтрами, offset и keyset |
| Экспорт CSV | за период, формат для Excel, защита от формул, постоянная память |
| Импорт CSV | worker pool, пачки, лимит размера, повтор без дублей |
| Отчёты | по категориям за период; месячный из `monthly_totals` |
| Курсы валют | сервис `rates` с курсами Нацбанка; клиент: кэш, singleflight, повторы, circuit breaker; отчёт в одной валюте |
| События | outbox → Kafka → consumer, защита от дублей |
| Аудит | маскирование → очередь → Kafka → MongoDB, TTL 30 дней |
| Телеметрия | Prometheus, Grafana, Jaeger, логи в Elasticsearch и Kibana |
| База | 8 миграций, составной индекс, замеры в `docs/perf.md` |
| Тесты | unit, интеграционные, goleak |

## Архитектура

```
cmd/api          сборка зависимостей, запуск, остановка
cmd/rates        сервис курсов со своей базой
cmd/fakebank     поддельный Нацбанк

internal/
  features/        бизнес-функции
    routes.go      собирает маршруты всех фич
    auth/          регистрация, логин
    account/       счета
    category/      категории и правила «магазин → категория»
    transaction/   операции
    importer/      импорт CSV и Kaspi PDF
    report/        отчёты, конвертация, подсчёт monthly_totals
    rate/          курсы: маршрут /rates и таблица курсов
    outbox/        отправка событий в Kafka
    audit/         запись аудита в Mongo
  integration/
    rates/         клиент сервиса курсов: кэш, singleflight, повторы
    ratesvc/       сам сервис курсов: банк, загрузка, база, HTTP
  platform/
    app/           apperr, config, breaker, ratelimit, csvfile
    brokers/       kafkax
    storage/       postgres, mongox, storerr
    web/           httpx, audit
    observability/ logx, metrics, tracing
    testutil/
test/integration тесты API и пайплайна
```

Внутри фичи слои лежат папками, есть только нужные:
```
delivery/     обработчики и маршруты
schema/       тела запросов и ответов
service/      бизнес-логика
repository/   Postgres или Mongo
model/        доменные структуры
```
Фичи зависят только в одну сторону: `account, category → transaction → importer`; `rate, transaction → report`. Обратный импорт Go не соберёт.
Чужой слой импортируем с именем фичи: `accountmodel`, `reportservice`.

Правило: `delivery → service → repository`, зависимости передаются интерфейсами. `platform` не знает о бизнес-слоях.

### Потоки данных

```
Запрос:  клиент → middleware → handler → service → repository → Postgres
События: транзакция + outbox_events → relay → Kafka transactions.events ┬→ aggregator → monthly_totals
                                                                     └→ budget-alerts → budget_alerts
Аудит:   middleware → очередь в памяти → Kafka http.audit → audit-writer → MongoDB
Курсы:   отчёт → integration/rates (кэш) → rates → Нацбанк
```

Два процесса: `cmd/api` (HTTP API, relay, три consumer) и `cmd/rates`.

## Что осталось

Требования к продукту и порядок работ: [mvp.md](mvp.md).

### 1. Исправить сейчас (мелочи)

- [x] `.env.example`: там похожий на настоящий `JWT_SECRET`, а репозиторий публичный. Заменить на заглушку, в своём `.env` сгенерировать новый. Из истории git старый не исчезнет.
- [x] `logs/api.log` закоммичен, хотя есть в `.gitignore`: `git rm --cached logs/api.log`.
- [x] Таймаут курсов: в `main.go` 2 с, в README 1 с. Выбрать одно.
- [x] `main.go`: два `log.Fatalf` внутри `run()` пропускают `defer`, вернуть `err`.
- [x] `.env.example`: добавить `RATES_URL`, `OTLP_ENDPOINT`, `LOG_FILE`.

### 2. Бизнес-функции (основное)

| № | Задача | Чему учит |
|---|---|---|
| 1 | ✅ Изменение и удаление транзакций с событиями и пересчётом `monthly_totals` | порядок событий, консистентность |
| 2 | ✅ Баланс счёта (считается запросом, не хранится) | покрывающий индекс |
| 3 | ✅ Переводы между счетами (одна операция с двумя счетами) | модель данных, `VIEW` |
| 4 | ✅ Изменение и удаление счетов и категорий | мягкое удаление, `FOR UPDATE` и `FOR KEY SHARE` |
| 5 | ✅ Бюджет по категории и предупреждение о превышении | второй потребитель событий |
| 6 | ✅ Отчёт в одной валюте по курсу | кэш, работа при недоступном сервисе |

### 3. Надёжность

- [x] Consumer повторяет ошибку обработки бесконечно и стопорит партицию: лимит попыток и dead-letter topic.
- [ ] Очистка старых `outbox_events` и `processed_events`.
- [x] Метрики отставания: неотправленные события и consumer lag.
- [x] Ограничение попыток логина.
- [ ] Таймауты HTTP-сервера, кроме `ReadHeaderTimeout`.

### 4. Доставка

- [x] Dockerfile и API внутри docker-compose. Сервис `rates` пока снаружи.
- [ ] CI в GitHub Actions: vet, тесты, интеграционные тесты.
- [ ] `golangci-lint`.
- [ ] OpenAPI-описание.

### По желанию
Refresh-токены, разделение API и consumers на отдельные процессы, Redis для кэша курсов.

## Порядок
1. Раздел 1.
2. CI, чтобы дальнейшие изменения проверялись сами.
3. Баланс и переводы.
4. Изменение и удаление транзакций.
5. Dead-letter topic и метрики отставания.
6. Остальное по желанию.
