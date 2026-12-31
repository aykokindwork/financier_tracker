package config

import (
	"fmt"
	"os"
)

// Rates это настройки сервиса курсов. Секретов finance он не знает.
type Rates struct {
	Addr         string
	MetricsAddr  string
	DBDSN        string
	BankURL      string
	OTLPEndpoint string
	LogFile      string
}

func LoadRates() (Rates, error) {
	cfg := Rates{
		// Только своя машина: авторизации между сервисами нет.
		Addr:         getenv("RATES_ADDR", "127.0.0.1:8090"),
		MetricsAddr:  getenv("RATES_METRICS_ADDR", ":2113"),
		DBDSN:        os.Getenv("RATES_DB_DSN"),
		BankURL:      getenv("BANK_URL", "https://nationalbank.kz"),
		OTLPEndpoint: getenv("OTLP_ENDPOINT", "localhost:4318"),
		LogFile:      getenv("RATES_LOG_FILE", "logs/rates.log"),
	}
	if cfg.DBDSN == "" {
		return Rates{}, fmt.Errorf("RATES_DB_DSN is required")
	}

	return cfg, nil
}
