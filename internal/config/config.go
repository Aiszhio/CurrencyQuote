package config

import (
	"log/slog"
	"time"
)

// Config - проверенные настройки запуска с явными эксплуатационными ограничениями
type Config struct {
	HTTPAddr string

	DatabaseURL   string
	DBMaxConns    int32
	DBMinConns    int32
	DBMaxLifetime time.Duration
	DBMaxIdle     time.Duration
	DBTimeout     time.Duration

	ProviderURL      string
	ProviderTimeout  time.Duration
	ProviderMaxBytes int64
	ProviderAttempts int

	SubmitAttempts    int
	RetryDelay        time.Duration
	HTTPTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	MaxBodyBytes      int64

	LogLevel  slog.Level
	LogFormat string
}

// Load - получает собранную конфигурацию окружения и проверяет согласованность настроек
func Load() (Config, error) {
	cfg, err := loadFromEnvironment()
	if err != nil {
		return Config{}, err
	}

	if err := validateConfig(cfg); err != nil {
		return Config{}, err
	}

	return cfg, nil
}
