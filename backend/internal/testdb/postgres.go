package testdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func Open(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("MIDR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MIDR_TEST_DATABASE_URL to run the PostgreSQL integration fixture")
	}
	connection, err := url.Parse(dsn)
	if err != nil || (connection.Scheme != "postgres" && connection.Scheme != "postgresql") {
		t.Fatal("MIDR_TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	admin, err := sql.Open("pgx", connection.String())
	if err != nil {
		t.Fatal("cannot open PostgreSQL test connection")
	}
	t.Cleanup(func() { _ = admin.Close() })
	schema := "midr_test_" + rand.Text()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Error(err)
		}
	})
	params := connection.Query()
	params.Set("search_path", schema)
	connection.RawQuery = params.Encode()
	database, err := sql.Open("pgx", connection.String())
	if err != nil {
		t.Fatal("cannot open isolated PostgreSQL test connection")
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}
