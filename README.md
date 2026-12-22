# Finance Tracker (backend)

Учебный бэкенд приложения для учёта личных финансов: счета, категории, транзакции.
Go, Gin, PostgreSQL + GORM, goose, docker-compose.

## Запуск
    cp .env.example .env
    make up
    make migrate-up
    make run

## Проверки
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

## Дальше
Импорт CSV, отчёты и индексы, outbox + Kafka, аудит-лог, observability (см. план).