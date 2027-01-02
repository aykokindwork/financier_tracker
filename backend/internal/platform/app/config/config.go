package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/mailx"
)

type Config struct {
	HTTPAddr       string
	DBDSN          string
	JWTSecret      string
	AccessTTL      time.Duration
	RefreshTTL     time.Duration
	ImportMaxBytes int64
	ImportWorkers  int
	KafkaBrokers   []string
	KafkaTopic     string
	MongoURI       string
	RatesURL       string
	RatesTTL       time.Duration
	OTLPEndpoint   string
	LogFile        string

	SMTP             mailx.Config
	PasswordResetURL string
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:  getenv("HTTP_ADDR", ":8080"),
		DBDSN:     os.Getenv("DB_DSN"),
		JWTSecret: os.Getenv("JWT_SECRET"),
	}
	if cfg.DBDSN == "" {
		return Config{}, fmt.Errorf("DB_DSN is required")
	}

	if len(cfg.JWTSecret) < 16 {
		return Config{}, fmt.Errorf("JWT_SECRET is required (min 16 chars)")
	}

	if err := loadTokens(&cfg); err != nil {
		return Config{}, err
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

	var err error
	if cfg.RatesTTL, err = duration("RATES_TTL", "10m"); err != nil {
		return Config{}, err
	}

	cfg.OTLPEndpoint = getenv("OTLP_ENDPOINT", "localhost:4318")

	if err := loadMail(&cfg); err != nil {
		return Config{}, err
	}

	cfg.LogFile = getenv("LOG_FILE", "logs/api.log")

	return cfg, nil
}

func loadTokens(cfg *Config) (err error) {
	if cfg.AccessTTL, err = duration("ACCESS_TOKEN_TTL", "15m"); err != nil {
		return err
	}

	if cfg.RefreshTTL, err = duration("REFRESH_TOKEN_TTL", "720h"); err != nil {
		return err
	}

	// Иначе access пережил бы свою сессию, и обновлять его было бы нечем.
	if cfg.RefreshTTL <= cfg.AccessTTL {
		return fmt.Errorf("REFRESH_TOKEN_TTL must be longer than ACCESS_TOKEN_TTL")
	}

	return nil
}

// duration читает срок вида 30s, 15m или 720h. Дней в этом формате нет.
func duration(key, def string) (time.Duration, error) {
	d, err := time.ParseDuration(getenv(key, def))
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration (like %s)", key, def)
	}

	return d, nil
}

func loadMail(cfg *Config) error {
	cfg.SMTP = mailx.Config{
		Addr:     getenv("SMTP_ADDR", "localhost:1025"),
		User:     os.Getenv("SMTP_USER"),
		Password: os.Getenv("SMTP_PASSWORD"),
		From:     getenv("MAIL_FROM", "no-reply@finance.local"),
	}
	if _, _, err := net.SplitHostPort(cfg.SMTP.Addr); err != nil {
		return fmt.Errorf("SMTP_ADDR must be host:port")
	}

	if a, err := mail.ParseAddress(cfg.SMTP.From); err != nil || a.Address != cfg.SMTP.From {
		return fmt.Errorf("MAIL_FROM must be an email address")
	}

	cfg.PasswordResetURL = getenv("PASSWORD_RESET_URL", "http://localhost:5173/reset-password")
	u, err := url.Parse(cfg.PasswordResetURL)
	if err != nil || u.Host == "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("PASSWORD_RESET_URL must be a page address (like https://example.com/reset-password)")
	}

	return nil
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
