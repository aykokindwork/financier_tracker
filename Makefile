# Минус: не падать, если .env нет (например, в CI).
-include .env
export

# Код Go лежит в backend, команды запускаются из корня
GO = go -C backend
MIGRATIONS_DIR = backend/migrations
# контейнер api пишет в ./logs от имени текущего пользователя хоста
export APP_UID := $(shell id -u)
export APP_GID := $(shell id -g)
TEST_DB_DSN ?= postgres://finance:finance@localhost:5432/finance_test?sslmode=disable
TEST_RATES_DB_DSN ?= postgres://finance:finance@localhost:5432/rates_test?sslmode=disable
RATES_DB_DSN ?= postgres://finance:finance@localhost:5432/rates?sslmode=disable
# $(call create-db,имя): создать базу, если её ещё нет
create-db = docker compose exec -T postgres psql -U finance -d postgres -tAc \
	"SELECT 1 FROM pg_database WHERE datname='$(1)'" | grep -q 1 || \
	docker compose exec -T postgres psql -U finance -d postgres -c "CREATE DATABASE $(1)"
KAFKA_BIN = docker compose exec -T kafka /opt/kafka/bin
KAFKA_ADDR = --bootstrap-server localhost:9092
DLQ ?= transactions.events.dlq

# -race ищет одновременный доступ к памяти без защиты. Из-за него bcrypt работал в 10 раз дольше,
# поэтому его внутренние вычисления (blowfish) не отслеживаем. За нашим кодом и самим bcrypt детектор следит.
RACE = -race -gcflags='golang.org/x/crypto/blowfish=-race=false'

.PHONY: up down run web web-gen web-check openapi openapi-check rates rates-run rates-fake fake-bank kafka-topic dlq-list dlq-replay \
	migrate-new migrate-up migrate-down migrate-status \
	lint vet test cover test-db test-integration test-stress check check-all \
	gen-csv seed explain

# Всё сразу: базы, миграции, топики, приложение, курсы. Папку logs создаём сами, иначе её создаст Docker от имени root.
up:
	mkdir -p logs
	docker compose up -d --build --wait

down:
	docker compose down

# Приложение без контейнера, для разработки. Контейнер api останавливаем: порт один.
# Полный путь к логу: go запускается из backend, а логи нужны в общей папке logs.
run: export LOG_FILE := $(abspath $(or $(LOG_FILE),logs/api.log))
run:
	docker compose stop api
	$(GO) run ./cmd/api

# --- Сайт ---
# Node запускается в контейнере, на хосте он не нужен.
NODE = docker run --rm --init --network host -u $(APP_UID):$(APP_GID) -e npm_config_cache=/tmp/npm \
	-v "$(CURDIR):/repo" -w /repo/frontend/web node:24-alpine

# Сайт для разработки: изменения сразу видны в браузере. Остановить Ctrl+C, вернуть контейнер: make up
web: frontend/web/node_modules
	docker compose stop web
	$(NODE) npm run dev

# Функции запросов из api/openapi.json, после make openapi
web-gen: frontend/web/node_modules
	$(NODE) npm run gen

web-check: frontend/web/node_modules
	$(NODE) sh -c 'npm run lint && npm test && npm run build'

frontend/web/node_modules: frontend/web/package-lock.json
	$(NODE) npm ci --no-audit --no-fund
	@touch $@

# Сервис курсов без контейнера, для разработки. Контейнер останавливаем: порт один. Вернуть его: make up
rates:
	docker compose stop rates
	@$(call create-db,rates)
	"$(MAKE)" rates-run

rates-run: export RATES_LOG_FILE := $(abspath $(or $(RATES_LOG_FILE),logs/rates.log))
rates-run:
	goose -dir $(MIGRATIONS_DIR)/rates postgres "$(RATES_DB_DSN)" up
	$(GO) run ./cmd/rates

# Поддельный Нацбанк на :8091. Работать с ним: make rates-fake
fake-bank:
	$(GO) run ./cmd/fakebank

# Отдельная база, чтобы выдуманные курсы не смешались с настоящими
rates-fake:
	docker compose stop rates
	@$(call create-db,rates_fake)
	"$(MAKE)" rates-run RATES_DB_DSN="$(subst /rates?,/rates_fake?,$(RATES_DB_DSN))" BANK_URL=http://localhost:8091

kafka-topic:
	docker compose run --rm kafka-topics

# События, которые не удалось обработать. Другой топик: make dlq-list DLQ=http.audit.dlq
dlq-list:
	@$(GO) run ./cmd/dlq list -topic $(DLQ)

dlq-replay:
	@$(GO) run ./cmd/dlq replay -topic $(DLQ)

kafka-read-audit:
	$(KAFKA_BIN)/kafka-console-consumer.sh $(KAFKA_ADDR) --topic http.audit \
		--from-beginning --timeout-ms 5000

kafka-read:
	$(KAFKA_BIN)/kafka-console-consumer.sh $(KAFKA_ADDR) --topic transactions.events \
		--from-beginning --timeout-ms 5000 \
		--property print.partition=true --property print.key=true

# --- Migrations ---
migrate-new:
	goose -dir $(MIGRATIONS_DIR) -s create $(name) sql

migrate-up:
	goose -dir $(MIGRATIONS_DIR) postgres "$(DB_DSN)" up

migrate-down:
	goose -dir $(MIGRATIONS_DIR) postgres "$(DB_DSN)" down

migrate-status:
	goose -dir $(MIGRATIONS_DIR) postgres "$(DB_DSN)" status

# --- OpenAPI ---
# Собирает api/openapi.json из комментариев над обработчиками.
SWAG := go run github.com/swaggo/swag/v2/cmd/swag@v2.0.0-rc6
openapi:
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && cd backend && \
	$(SWAG) init --quiet --v3.1 --parseInternal --outputTypes json -g routes.go -d internal/features,internal/platform/web/httpx -o "$$tmp" && \
	go run ./scripts/openapi "$$tmp/swagger.json" ../api/openapi.json

# Файл должен совпадать с комментариями: забыли make openapi, и CI не пройдёт.
openapi-check: openapi
	git diff --exit-code api/openapi.json

# --- Checks & Tests ---
# установка: https://golangci-lint.run/docs/welcome/install/
lint:
	cd backend && golangci-lint run ./...

vet:
	$(GO) vet ./...
	$(GO) vet -tags=integration ./...

test:
	$(GO) test ./... $(RACE) -count=1

cover:
	$(GO) test ./... -cover -count=1

test-db:
	@$(call create-db,finance_test)
	@$(call create-db,rates_test)

# Только тесты с базой. Остальные запускает make test
test-integration: test-db
	TEST_DB_DSN="$(TEST_DB_DSN)" TEST_RATES_DB_DSN="$(TEST_RATES_DB_DSN)" $(GO) test -tags=integration ./test/integration $(RACE) -count=1

# повторы для поиска редких гонок
test-stress: test-db
	TEST_DB_DSN="$(TEST_DB_DSN)" $(GO) test -tags=integration -p 1 ./test/integration $(RACE) -count=20 -run Concurrent

check: vet test

check-all: check test-integration test-stress

# --- Data & Perf ---
gen-csv:
	@{ echo "occurred_at,account,category,amount,description"; \
	seq 1 100000 | sed 's/.*/2026-12-20,Card,Food,12.50,row &/'; } > backend/testdata/big.csv

seed:
	docker compose exec -T postgres psql -U finance -d finance < backend/scripts/seed.sql

explain:
	docker compose exec -T postgres psql -U finance -d finance < backend/scripts/explain.sql

reconcile:
	docker compose exec -T postgres psql -U finance -d finance < backend/scripts/reconcile.sql