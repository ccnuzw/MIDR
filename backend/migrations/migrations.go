package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
)

//go:embed *.sql
var files embed.FS

func Apply(ctx context.Context, database *sql.DB) error {
	versions, err := fs.Glob(files, "*.sql")
	if err != nil {
		return err
	}
	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	if _, err := transaction.ExecContext(ctx, `SELECT pg_advisory_xact_lock(1371261762, 1)`); err != nil {
		return err
	}
	if _, err := transaction.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return err
	}
	for _, version := range versions {
		if err := applyVersion(ctx, transaction, version); err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
	}
	return transaction.Commit()
}

func applyVersion(ctx context.Context, transaction *sql.Tx, version string) error {
	statement, err := files.ReadFile(version)
	if err != nil {
		return err
	}
	checksum := fmt.Sprintf("%x", sha256.Sum256(statement))
	var applied string
	err = transaction.QueryRowContext(ctx, `SELECT checksum FROM schema_migrations WHERE version = $1`, version).Scan(&applied)
	if err == nil {
		if applied != checksum {
			return errors.New("applied checksum does not match")
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := transaction.ExecContext(ctx, string(statement)); err != nil {
		return err
	}
	_, err = transaction.ExecContext(ctx, `INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)`, version, checksum)
	return err
}
