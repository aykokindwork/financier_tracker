#!/bin/sh
# Создаёт топики, если их ещё нет. Запускается внутри контейнера kafka-topics.
set -e

create() {
	/opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:29092 --create --if-not-exists \
		--partitions 3 --replication-factor 1 --topic "$@"
}

create transactions.events
create http.audit
# В DLQ события ждут человека, поэтому 30 дней вместо обычных 7.
create transactions.events.dlq --config retention.ms=2592000000
create http.audit.dlq --config retention.ms=2592000000
