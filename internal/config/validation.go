package config

import (
	"fmt"
	"net"
	"net/url"
)

// validateConfig - проверяет согласованность собранной конфигурации и допустимость адресов
func validateConfig(cfg Config) error {
	if cfg.DBMinConns > cfg.DBMaxConns {
		return fmt.Errorf("DB_MIN_CONNS must not exceed DB_MAX_CONNS")
	}

	if _, _, err := net.SplitHostPort(cfg.HTTPAddr); err != nil {
		return fmt.Errorf("HTTP_ADDR: %w", err)
	}

	if err := validateDatabaseURL(cfg.DatabaseURL); err != nil {
		return err
	}

	if err := validateProviderURL(cfg.ProviderURL); err != nil {
		return err
	}

	if cfg.LogFormat != "json" && cfg.LogFormat != "text" {
		return fmt.Errorf("LOG_FORMAT must be json or text")
	}

	return nil
}

// validateDatabaseURL - проверяет абсолютный адрес PostgreSQL без раскрытия строки подключения
func validateDatabaseURL(value string) error {
	address, err := url.Parse(value)
	if err != nil || address.Host == "" {
		return fmt.Errorf("DATABASE_URL must be an absolute URL")
	}

	if address.Scheme != "postgres" && address.Scheme != "postgresql" {
		return fmt.Errorf("DATABASE_URL must use postgres or postgresql")
	}

	return nil
}

// validateProviderURL - проверяет HTTP-адрес поставщика без учётных данных и фрагмента
func validateProviderURL(value string) error {
	address, err := url.Parse(value)
	if err != nil || address.Host == "" {
		return fmt.Errorf("PROVIDER_URL must be an absolute URL")
	}

	if address.Scheme != "http" && address.Scheme != "https" {
		return fmt.Errorf("PROVIDER_URL must use HTTP or HTTPS without credentials or a fragment")
	}

	if address.User != nil || address.Fragment != "" {
		return fmt.Errorf("PROVIDER_URL must use HTTP or HTTPS without credentials or a fragment")
	}

	return nil
}
