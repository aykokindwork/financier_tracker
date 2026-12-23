include .env
export

up:
	docker compose up -d
down:
	docker compose down
run:
	go run ./cmd/api


MIGRATIONS_DIR=migrations

migrate-new:
	goose -dir $(MIGRATIONS_DIR) -s create $(name) sql
migrate-up:
	goose -dir $(MIGRATIONS_DIR) postgres "$(DB_DSN)" up
migrate-down:
	goose -dir $(MIGRATIONS_DIR) postgres "$(DB_DSN)" down
migrate-status:
	goose -dir $(MIGRATIONS_DIR) postgres "$(DB_DSN)" status

vet:
	go vet ./...
	go vet -tags=integration ./...

check-all: check test-integration test-stress

gen-csv:
	@{ echo "occurred_at,account,category,amount,description"; \
	seq 1 100000 | sed 's/.*/2026-12-20,Card,Food,12.50,row &/'; } > testdata/big.csv

test:
	go test ./... -race -count=1

cover:
	go test ./... -cover -count=1

check: vet test

TEST_DB_DSN ?= postgres://finance:finance@localhost:5432/finance_test?sslmode=disable

test-db:
	@docker compose exec -T postgres psql -U finance -d postgres -tc "SELECT 1 FROM pg_database WHERE datname='finance_test'" | grep -q 1 || \
		docker compose exec -T postgres psql -U finance -d postgres -c "CREATE DATABASE finance_test"

# -p 1: пакеты по очереди, они делят одну БД
test-integration: test-db
	TEST_DB_DSN="$(TEST_DB_DSN)" go test -tags=integration -p 1 ./... -race -count=1

# повторы для поиска редких гонок
test-stress: test-db
	TEST_DB_DSN="$(TEST_DB_DSN)" go test -tags=integration -p 1 ./internal/delivery/http -race -count=20 -run Concurrent

check-all: vet test test-integration

seed:
	docker compose exec -T postgres psql -U finance -d finance < scripts/seed.sql