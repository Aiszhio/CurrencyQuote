package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// loadFromEnvironment - собирает типизированную конфигурацию из настроек отдельных компонентов
func loadFromEnvironment() (Config, error) {
	var cfg Config

	if err := loadDatabaseSettings(&cfg); err != nil {
		return Config{}, err
	}

	if err := loadHTTPSettings(&cfg); err != nil {
		return Config{}, err
	}

	if err := loadProviderSettings(&cfg); err != nil {
		return Config{}, err
	}

	if err := loadApplicationSettings(&cfg); err != nil {
		return Config{}, err
	}

	if err := loadLoggingSettings(&cfg); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// loadDatabaseSettings - читает подключение, ограничения пула и тайм-ауты PostgreSQL
func loadDatabaseSettings(cfg *Config) error {
	cfg.DatabaseURL = os.Getenv("DATABASE_URL")

	maxConns, err := readIntegerEnv("DB_MAX_CONNS", "8", 1, 100)
	if err != nil {
		return err
	}

	minConns, err := readIntegerEnv("DB_MIN_CONNS", "1", 0, 100)
	if err != nil {
		return err
	}

	cfg.DBMaxConns = int32(maxConns)
	cfg.DBMinConns = int32(minConns)

	cfg.DBMaxLifetime, err = readDurationEnv("DB_MAX_LIFETIME", "1h")
	if err != nil {
		return err
	}

	cfg.DBMaxIdle, err = readDurationEnv("DB_MAX_IDLE", "5m")
	if err != nil {
		return err
	}

	cfg.DBTimeout, err = readDurationEnv("DB_TIMEOUT", "3s")
	if err != nil {
		return err
	}

	return nil
}

// loadHTTPSettings - читает адрес, тайм-ауты и ограничение тела входящего HTTP-запроса
func loadHTTPSettings(cfg *Config) error {
	cfg.HTTPAddr = readStringEnv("HTTP_ADDR", ":8080")

	var err error

	cfg.HTTPTimeout, err = readDurationEnv("HTTP_TIMEOUT", "15s")
	if err != nil {
		return err
	}

	cfg.ReadHeaderTimeout, err = readDurationEnv("READ_HEADER_TIMEOUT", "3s")
	if err != nil {
		return err
	}

	cfg.IdleTimeout, err = readDurationEnv("IDLE_TIMEOUT", "60s")
	if err != nil {
		return err
	}

	cfg.MaxBodyBytes, err = readIntegerEnv("MAX_BODY_BYTES", "4096", 1, 1048576)
	if err != nil {
		return err
	}

	return nil
}

// loadProviderSettings - читает адрес поставщика и ограничения внешних HTTP-запросов
func loadProviderSettings(cfg *Config) error {
	cfg.ProviderURL = readStringEnv("PROVIDER_URL", "https://api.frankfurter.dev/v2/rates")

	var err error

	cfg.ProviderTimeout, err = readDurationEnv("PROVIDER_TIMEOUT", "5s")
	if err != nil {
		return err
	}

	cfg.ProviderMaxBytes, err = readIntegerEnv("PROVIDER_MAX_BYTES", "65536", 1, 1048576)
	if err != nil {
		return err
	}

	attempts, err := readIntegerEnv("PROVIDER_ATTEMPTS", "2", 1, 10)
	if err != nil {
		return err
	}

	cfg.ProviderAttempts = int(attempts)

	return nil
}

// loadApplicationSettings - читает повторы постановки заявок, паузу и бюджет остановки
func loadApplicationSettings(cfg *Config) error {
	attempts, err := readIntegerEnv("SUBMIT_ATTEMPTS", "3", 1, 10)
	if err != nil {
		return err
	}

	cfg.SubmitAttempts = int(attempts)

	cfg.RetryDelay, err = readDurationEnv("RETRY_DELAY", "500ms")
	if err != nil {
		return err
	}

	cfg.ShutdownTimeout, err = readDurationEnv("SHUTDOWN_TIMEOUT", "10s")
	if err != nil {
		return err
	}

	return nil
}

// loadLoggingSettings - читает формат и разбирает уровень структурированного логирования
func loadLoggingSettings(cfg *Config) error {
	cfg.LogFormat = readStringEnv("LOG_FORMAT", "json")

	level := readStringEnv("LOG_LEVEL", "INFO")
	if err := cfg.LogLevel.UnmarshalText([]byte(level)); err != nil {
		return fmt.Errorf("LOG_LEVEL: %w", err)
	}

	return nil
}

// readStringEnv - возвращает явно заданную строку окружения или значение по умолчанию
func readStringEnv(name, fallback string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}

	return fallback
}

// readDurationEnv - читает положительную длительность и указывает имя неверной настройки
func readDurationEnv(name, fallback string) (time.Duration, error) {
	value, err := time.ParseDuration(readStringEnv(name, fallback))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}

	return value, nil
}

// readIntegerEnv - читает целое число в допустимых границах до преобразования в целевой тип
func readIntegerEnv(name, fallback string, minimum, maximum int64) (int64, error) {
	value, err := strconv.ParseInt(readStringEnv(name, fallback), 10, 64)
	if err != nil || value < minimum || value > maximum {
		return 0, fmt.Errorf("%s must be between %d and %d", name, minimum, maximum)
	}

	return value, nil
}
