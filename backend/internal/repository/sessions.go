package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"midr/backend/internal/domain"
)

const accountFields = `account.id, account.normalized_email, member.display_name, member.org_id, member.role, account.auth_version, account.password_hash, member.state`

func (store *Identity) FindAccount(ctx context.Context, email string) (domain.Account, error) {
	return readAccount(store.database.QueryRowContext(ctx, `SELECT `+accountFields+` FROM accounts account JOIN memberships member ON member.account_id = account.id WHERE account.normalized_email = $1`, email))
}

func readAccount(row *sql.Row) (domain.Account, error) {
	var account domain.Account
	err := row.Scan(&account.ID, &account.Email, &account.DisplayName, &account.Organization, &account.Role, &account.AuthVersion, &account.PasswordHash, &account.Membership)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return account, err
}

func (store *Identity) CreateSession(ctx context.Context, account domain.Account, digest []byte) error {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	current, err := readAccount(transaction.QueryRowContext(ctx, `SELECT `+accountFields+` FROM accounts account JOIN memberships member ON member.account_id = account.id WHERE account.id = $1 AND member.org_id = $2 FOR UPDATE OF account`, account.ID, account.Organization))
	if errors.Is(err, domain.ErrNotFound) || (err == nil && (current.Membership != "active" || account.AuthVersion != current.AuthVersion)) {
		return domain.ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	if _, err := transaction.ExecContext(ctx, `INSERT INTO login_sessions (account_id, org_id, token_digest, auth_version, expires_at) VALUES ($1, $2, $3, $4, now() + interval '7 days')`, account.ID, account.Organization, digest, current.AuthVersion); err != nil {
		return err
	}
	return transaction.Commit()
}

func (store *Identity) ResolveSession(ctx context.Context, digest []byte) (domain.Session, error) {
	var session domain.Session
	err := store.database.QueryRowContext(ctx, `UPDATE login_sessions session SET last_seen_at = GREATEST(session.last_seen_at, now())
		FROM accounts account, memberships member
		WHERE session.token_digest = $1 AND account.id = session.account_id AND member.account_id = account.id AND member.org_id = session.org_id
		AND session.auth_version = account.auth_version AND member.state = 'active'
		AND session.revoked_at IS NULL AND session.expires_at > now() AND session.last_seen_at > now() - interval '30 minutes'
		RETURNING session.id, account.id, account.normalized_email, member.display_name, member.org_id, member.role, account.auth_version`, digest).
		Scan(&session.SessionID, &session.ID, &session.Email, &session.DisplayName, &session.Organization, &session.Role, &session.AuthVersion)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrUnauthenticated
	}
	return session, err
}

func (store *Identity) UpdateDisplayName(ctx context.Context, session domain.Session, name string) error {
	changed, err := store.database.ExecContext(ctx, `UPDATE memberships member SET display_name = $1, updated_at = now() FROM accounts account
		WHERE member.account_id = $2 AND member.org_id = $3 AND member.state = 'active' AND account.id = member.account_id AND account.auth_version = $4`,
		name, session.ID, session.Organization, session.AuthVersion)
	if err == nil {
		if count, _ := changed.RowsAffected(); count == 0 {
			return domain.ErrUnauthenticated
		}
	}
	return err
}

func (store *Identity) ListSessions(ctx context.Context, session domain.Session, before time.Time, beforeID string, limit int) ([]domain.SessionInfo, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT id, id = $3, created_at, last_seen_at, expires_at FROM login_sessions
		WHERE org_id = $1 AND account_id = $2 AND auth_version = $4 AND revoked_at IS NULL AND expires_at > now() AND last_seen_at > now() - interval '30 minutes'
		AND ($5::timestamptz IS NULL OR (created_at, id) < ($5, NULLIF($6, '')::uuid))
		ORDER BY created_at DESC, id DESC LIMIT $7`, session.Organization, session.ID, session.SessionID, session.AuthVersion, nullableTime(before), beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.SessionInfo, 0)
	for rows.Next() {
		var item domain.SessionInfo
		if err := rows.Scan(&item.ID, &item.Current, &item.CreatedAt, &item.LastSeenAt, &item.ExpiresAt); err != nil {
			return nil, err
		}
		item.CreatedAt, item.LastSeenAt, item.ExpiresAt = item.CreatedAt.UTC(), item.LastSeenAt.UTC(), item.ExpiresAt.UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func (store *Identity) RevokeSession(ctx context.Context, session domain.Session, sessionID string) error {
	result, err := store.database.ExecContext(ctx, `UPDATE login_sessions SET revoked_at = coalesce(revoked_at, now()) WHERE id::text = $1 AND org_id = $2 AND account_id = $3`, sessionID, session.Organization, session.ID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (store *Identity) ChangePassword(ctx context.Context, session domain.Session, hash string) error {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	var accountID string
	err = transaction.QueryRowContext(ctx, `UPDATE accounts SET password_hash = $1, auth_version = auth_version + 1 WHERE id = $2 AND auth_version = $3
		AND EXISTS (SELECT 1 FROM memberships WHERE org_id = $4 AND account_id = $2 AND state = 'active') RETURNING id`,
		hash, session.ID, session.AuthVersion, session.Organization).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrUnauthenticated
	}
	if err != nil {
		return err
	}
	if _, err := transaction.ExecContext(ctx, `UPDATE login_sessions SET revoked_at = now() WHERE account_id = $1 AND revoked_at IS NULL`, accountID); err != nil {
		return err
	}
	return transaction.Commit()
}
