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