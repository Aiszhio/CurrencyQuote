package testutil

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Database - создаёт отдельную схему с миграциями для интеграционного теста
func Database(t *testing.T) *pgxpool.Pool {
	t.Helper()

	connection := os.Getenv("TEST_DATABASE_URL")
	if connection == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	admin, err := pgxpool.New(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}

	schema := "test_" + uuid.NewString()[:8]

	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()

		t.Fatal(err)
	}

	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()

		if _, err := admin.Exec(cleanupCtx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Errorf("drop isolated test schema: %v", err)
		}

		admin.Close()
	})

	cfg, err := pgxpool.ParseConfig(connection)
	if err != nil {
		t.Fatal(err)
	}

	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 8

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	Migrate(t, pool, "up")

	return pool
}

// Migrate - применяет или откатывает миграции Goose в изолированной схеме теста
func Migrate(t *testing.T, pool *pgxpool.Pool, direction string) {
	t.Helper()

	_, source, _, _ := runtime.Caller(0)
	projectDir := filepath.Join(filepath.Dir(source), "../..")
	migrationDir := filepath.Join(projectDir, "migrations")
	goosePath := filepath.Join(projectDir, ".tools", "bin", "goose")

	if runtime.GOOS == "windows" {
		goosePath += ".exe"
	}

	if _, err := os.Stat(goosePath); err != nil {
		t.Fatalf("Goose is unavailable; run make goose-install: %v", err)
	}

	connection, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil || connection.Host == "" {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL URL")
	}

	query := connection.Query()
	query.Set("search_path", pool.Config().ConnConfig.RuntimeParams["search_path"])
	connection.RawQuery = query.Encode()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, goosePath, "-env", "none", "-dir", migrationDir, direction)
	command.Env = append(
		os.Environ(),
		"GOOSE_DRIVER=postgres",
		"GOOSE_DBSTRING="+connection.String(),
		"GOOSE_TABLE=goose_db_version",
	)

	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("goose %s: %v\n%s", direction, err, output)
	}
}
