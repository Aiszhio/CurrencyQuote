package config

import "testing"

// cleanEnvironment - изолирует проверяемые настройки от окружения разработчика
func cleanEnvironment(t *testing.T) {
	t.Helper()

	defaults := map[string]string{
		"DATABASE_URL":        "postgres://quotes:quotes@localhost:5432/quotes?sslmode=disable",
		"HTTP_ADDR":           ":8080",
		"PROVIDER_URL":        "https://api.frankfurter.dev/v2/rates",
		"DB_MAX_CONNS":        "8",
		"DB_MIN_CONNS":        "1",
		"DB_TIMEOUT":          "3s",
		"DB_MAX_LIFETIME":     "1h",
		"DB_MAX_IDLE":         "5m",
		"PROVIDER_TIMEOUT":    "5s",
		"PROVIDER_MAX_BYTES":  "65536",
		"PROVIDER_ATTEMPTS":   "2",
		"SUBMIT_ATTEMPTS":     "3",
		"RETRY_DELAY":         "500ms",
		"HTTP_TIMEOUT":        "15s",
		"READ_HEADER_TIMEOUT": "3s",
		"IDLE_TIMEOUT":        "60s",
		"SHUTDOWN_TIMEOUT":    "10s",
		"MAX_BODY_BYTES":      "4096",
		"LOG_LEVEL":           "INFO",
		"LOG_FORMAT":          "json",
	}

	for name, value := range defaults {
		t.Setenv(name, value)
	}
}

// TestLoad - проверяет разбор типизированных настроек и отклонение неверных значений
func TestLoad(t *testing.T) {
	cleanEnvironment(t)
	if cfg, err := Load(); err != nil || cfg.DBMaxConns != 8 {
		t.Fatalf("load defaults: %+v %v", cfg, err)
	}

	for _, test := range []struct {
		key   string
		value string
	}{
		{"DATABASE_URL", ""},
		{"DATABASE_URL", "https://localhost"},
		{"HTTP_ADDR", "8080"},
		{"DB_TIMEOUT", "0s"},
		{"DB_MAX_CONNS", "0"},
		{"DB_MIN_CONNS", "9"},
		{"MAX_BODY_BYTES", "-1"},
		{"SUBMIT_ATTEMPTS", "100"},
		{"PROVIDER_URL", "ftp://host"},
		{"PROVIDER_TIMEOUT", "invalid"},
		{"LOG_LEVEL", "LOUD"},
		{"LOG_FORMAT", "xml"},
	} {
		t.Run(test.key+test.value, func(t *testing.T) {
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("accepted %s=%q", test.key, test.value)
			}
		})
	}
}
