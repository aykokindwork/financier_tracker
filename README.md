# Finance tracker

## Запуск
Нужны Go, Docker и goose (`go install github.com/pressly/goose/v3/cmd/goose@v3.30.2`).

```bash
cp .env.example .env
make up
make migrate-up
make run
```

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

## Проверки
- `make check`: vet и unit-тесты с `-race`
- `make check-all`: плюс интеграционные и стресс (нужен `make up`)
- `make gen-csv`: файл на 100k строк