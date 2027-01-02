package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoad_TokenTTL(t *testing.T) {
	for name, tc := range map[string]struct {
		access, refresh         string
		wantAccess, wantRefresh time.Duration
		err                     string
	}{
		"default":             {"", "", 15 * time.Minute, 30 * 24 * time.Hour, ""},
		"custom":              {"5m", "168h", 5 * time.Minute, 7 * 24 * time.Hour, ""},
		"days are unknown":    {"", "30d", 0, 0, "REFRESH_TOKEN_TTL must be"},
		"no unit":             {"15", "", 0, 0, "ACCESS_TOKEN_TTL must be"},
		"zero":                {"", "0s", 0, 0, "REFRESH_TOKEN_TTL must be"},
		"negative":            {"-5m", "", 0, 0, "ACCESS_TOKEN_TTL must be"},
		"refresh is shorter":  {"1h", "30m", 0, 0, "longer than ACCESS_TOKEN_TTL"},
		"refresh is the same": {"1h", "60m", 0, 0, "longer than ACCESS_TOKEN_TTL"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DB_DSN", "postgres://test")
			t.Setenv("JWT_SECRET", "test-secret-1234567890")
			t.Setenv("ACCESS_TOKEN_TTL", tc.access)
			t.Setenv("REFRESH_TOKEN_TTL", tc.refresh)
			cfg, err := Load()
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
				return
			}

			require.NoError(t, err)
			require.Equal(t, tc.wantAccess, cfg.AccessTTL)
			require.Equal(t, tc.wantRefresh, cfg.RefreshTTL)
		})
	}
}
