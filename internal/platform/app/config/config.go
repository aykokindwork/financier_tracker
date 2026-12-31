package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr       string
	DBDSN          string
	JWTSecret      string
	TokenTTL       time.Duration
	ImportMaxBytes int64
	ImportWorkers  int
	KafkaBrokers   []string
	KafkaTopic     string
	MongoURI       string
	RatesURL       string
	RatesTTL       time.Duration
	OTLPEndpoint   string
	LogFile        string
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:  getenv("HTTP_ADDR", ":8080"),
		DBDSN:     os.Getenv("DB_DSN"),
		JWTSecret: os.Getenv("JWT_SECRET"),
		TokenTTL:  time.Hour,
	}
	if cfg.DBDSN == "" {
		return Config{}, fmt.Errorf("DB_DSN is required")
	}

	if len(cfg.JWTSecret) < 16 {
		return Config{}, fmt.Errorf("JWT_SECRET is required (min 16 chars)")
	}

	cfg.ImportMaxBytes = 20 << 20
	if v := os.Getenv("IMPORT_MAX_BYTES"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("IMPORT_MAX_BYTES must be a positive integer")
		}

		cfg.ImportMaxBytes = n
	}

	cfg.ImportWorkers = 4
	if v := os.Getenv("IMPORT_WORKERS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 16 {
			return Config{}, fmt.Errorf("IMPORT_WORKERS must be an integer from 1 to 16")
		}

		cfg.ImportWorkers = n
	}

	cfg.KafkaBrokers = KafkaBrokers()
	cfg.KafkaTopic = getenv("KAFKA_TOPIC", "transactions.events")

	cfg.MongoURI = getenv("MONGO_URI", "mongodb://localhost:27017")

	cfg.RatesURL = getenv("RATES_URL", "http://localhost:8090")

	ttl, err := time.ParseDuration(getenv("RATES_TTL", "10m"))
	if err != nil || ttl <= 0 {
		return Config{}, fmt.Errorf("RATES_TTL must be a positive duration (like 10m)")
	}

	cfg.RatesTTL = ttl

	cfg.OTLPEndpoint = getenv("OTLP_ENDPOINT", "localhost:4318")

	cfg.LogFile = getenv("LOG_FILE", "logs/api.log")

	return cfg, nil
}

// KafkaBrokers отдельно от Load: командам для Kafka база и секреты не нужны.
func KafkaBrokers() []string {
	return strings.Split(getenv("KAFKA_BROKERS", "localhost:9092"), ",")
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}

	return def
}
