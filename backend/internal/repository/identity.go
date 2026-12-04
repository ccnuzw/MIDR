package repository

import (
	"context"
	"database/sql"
	"errors"

	"midr/backend/internal/domain"
)

type Identity struct {
	database *sql.DB
}

func NewIdentity(database *sql.DB) *Identity {
	return &Identity{database: database}
}

func (store *Identity) CreateOrganizationOwner(ctx context.Context, organization, email, passwordHash string) error {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	var organizationID, accountID string
	err = transaction.QueryRowContext(ctx, `INSERT INTO organizations (name) VALUES ($1) ON CONFLICT DO NOTHING RETURNING id`, organization).Scan(&organizationID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if err := transaction.QueryRowContext(ctx, `INSERT INTO accounts (normalized_email, password_hash) VALUES ($1, $2) RETURNING id`, email, passwordHash).Scan(&accountID); err != nil {
		return err
	}
	if _, err := transaction.ExecContext(ctx, `INSERT INTO memberships (org_id, account_id, display_name, role, state) VALUES ($1, $2, '所有者', 'owner', 'active')`, organizationID, accountID); err != nil {
		return err
	}
	return transaction.Commit()
}
