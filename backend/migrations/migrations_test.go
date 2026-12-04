package migrations_test

import (
	"testing"

	"midr/backend/internal/testdb"
	"midr/backend/migrations"
)

func TestIdentitySchemaMigration(t *testing.T) {
	for _, upgrade := range []bool{false, true} {
		name := "empty"
		if upgrade {
			name = "readiness-only database"
		}
		t.Run(name, func(t *testing.T) {
			database := testdb.Open(t)
			if upgrade {
				if err := database.PingContext(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := migrations.Apply(t.Context(), database); err != nil {
					t.Fatal(err)
				}
			}
			var recorded int
			if err := database.QueryRowContext(t.Context(), `SELECT count(*) FROM schema_migrations WHERE version = '0001_identity.sql'`).Scan(&recorded); err != nil || recorded != 1 {
				t.Fatalf("migration records = %d, error = %v", recorded, err)
			}
			var memberships int
			if err := database.QueryRowContext(t.Context(), `SELECT count(*) FROM memberships`).Scan(&memberships); err != nil || memberships != 0 {
				t.Fatalf("membership rows = %d, error = %v", memberships, err)
			}
		})
	}
}

func TestIdentityMigrationRetry(t *testing.T) {
	database := testdb.Open(t)
	ctx := t.Context()
	if _, err := database.ExecContext(ctx, `CREATE TABLE accounts (id integer PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, database); err == nil {
		t.Fatal("expected migration to fail on an incompatible table")
	}
	var rolledBack bool
	if err := database.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations') IS NULL AND to_regclass('organizations') IS NULL`).Scan(&rolledBack); err != nil || !rolledBack {
		t.Fatalf("migration rollback = %t, error = %v", rolledBack, err)
	}
	if _, err := database.ExecContext(ctx, `DROP TABLE accounts`); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, database); err != nil {
		t.Fatal(err)
	}
}
