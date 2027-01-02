# Этап 1: здесь есть Go, собираем программы. В готовый образ этот этап не попадает.
FROM golang:1.26-alpine AS build
WORKDIR /src

# Сначала только список библиотек: пока он не менялся, Docker берёт их из кэша.
COPY go.mod go.sum ./
RUN go mod download
# goose той же версии, что в go.mod. Теги убирают драйверы чужих баз.
RUN CGO_ENABLED=0 go install \
    -tags='no_clickhouse no_mssql no_mysql no_sqlite3 no_libsql no_vertica no_ydb no_duckdb' \
    "github.com/pressly/goose/v3/cmd/goose@$(go list -m -f '{{.Version}}' github.com/pressly/goose/v3)"

COPY cmd ./cmd
COPY internal ./internal
# CGO_ENABLED=0: один файл без системных библиотек, запустится в любом Linux.
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/ ./cmd/api ./cmd/rates

# Этап 2а: миграции. Отработал и закрылся.
FROM alpine:3.22 AS migrate
COPY --from=build /go/bin/goose /usr/local/bin/goose
COPY migrations /migrations
USER 1000:1000
ENTRYPOINT ["goose", "-dir", "/migrations", "up"]

# Этап 2б: само приложение.
FROM alpine:3.22 AS api
WORKDIR /app
COPY --from=build /out/api ./api
# Не root: если приложение взломают, прав у взломщика будет меньше.
USER 1000:1000
EXPOSE 8080 2112
# Без sh -c: сигнал остановки приходит прямо в программу, и она успевает закончить запросы.
ENTRYPOINT ["/app/api"]

# Этап 2в: сервис курсов.
FROM alpine:3.22 AS rates
WORKDIR /app
COPY --from=build /out/rates ./rates
USER 1000:1000
EXPOSE 8090 2113
ENTRYPOINT ["/app/rates"]
