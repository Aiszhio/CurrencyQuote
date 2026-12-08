package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"currencyquote/internal/config"
	"currencyquote/internal/makers"
)

// main - возвращает код завершения после освобождения ресурсов
func main() {
	os.Exit(run())
}

// run - загружает конфигурацию и преобразует сигналы ОС в отмену приложения
func run() int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "configuration:", err)

		return 1
	}

	log := makers.Logger(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	application, err := makers.New(ctx, cfg, log)
	if err != nil {
		log.Error("initialize application", "error", err)

		return 1
	}

	if err := application.Run(ctx); err != nil {
		log.Error("run application", "error", err)

		return 1
	}

	return 0
}
