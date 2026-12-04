package repository

import (
	"context"
	"database/sql"
	"errors"

	"midr/backend/internal/domain"
)

const memberFields = `account.id, account.normalized_email, member.display_name, member.role, member.state, member.updated_at`

type scanner interface{ Scan(...any) error }

func readMember(source scanner) (domain.Member, error) {
	var member domain.Member
	err := source.Scan(&member.ID, &member.Email, &member.DisplayName, &member.Role, &member.State, &member.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	member.UpdatedAt = member.UpdatedAt.UTC()
	return member, err
}

func collect[Item any](rows *sql.Rows, err error, scan func(scanner) (Item, error)) ([]Item, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Item, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (store *Identity) Member(ctx context.Context, session domain.Session, id string) (domain.Member, error) {
	return readMember(store.database.QueryRowContext(ctx, `SELECT `+memberFields+` FROM memberships member JOIN accounts account ON account.id = member.account_id WHERE member.org_id = $1 AND member.account_id::text = $2`, session.Organization, id))
}

func (store *Identity) Members(ctx context.Context, session domain.Session, filter domain.MemberFilter) ([]domain.Member, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT `+memberFields+` FROM memberships member JOIN accounts account ON account.id = member.account_id
		WHERE member.org_id = $1 AND ($2 = '' OR member.role = $2) AND ($3 = '' OR member.state = $3)
		AND ($4 = '' OR strpos(lower(account.normalized_email), lower($4)) > 0 OR strpos(lower(member.display_name), lower($4)) > 0)
		AND ($5::timestamptz IS NULL OR (member.updated_at, account.id) < ($5, NULLIF($6, '')::uuid))
		ORDER BY member.updated_at DESC, account.id DESC LIMIT $7`, session.Organization, filter.Role, filter.State, filter.Query, nullableTime(filter.Before), filter.BeforeID, filter.Limit)
	return collect(rows, err, readMember)
}

func (store *Identity) Invitations(ctx context.Context, session domain.Session, filter domain.MemberFilter) ([]domain.Invitation, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT id, normalized_email, state, expires_at, created_at FROM (
		SELECT id, normalized_email, expires_at, created_at,
		CASE WHEN consumed_at IS NOT NULL THEN 'accepted' WHEN revoked_at IS NOT NULL THEN 'revoked' WHEN expires_at <= now() THEN 'expired' ELSE 'pending' END AS state
		FROM invitations WHERE org_id = $1) entries
		WHERE ($2 = '' OR state = $2) AND ($3 = '' OR strpos(lower(normalized_email), lower($3)) > 0)
		AND ($4::timestamptz IS NULL OR (created_at, id) < ($4, NULLIF($5, '')::uuid))
		ORDER BY created_at DESC, id DESC LIMIT $6`, session.Organization, filter.State, filter.Query, nullableTime(filter.Before), filter.BeforeID, filter.Limit)
	return collect(rows, err, func(row scanner) (domain.Invitation, error) {
		var item domain.Invitation
		err := row.Scan(&item.ID, &item.Email, &item.State, &item.ExpiresAt, &item.CreatedAt)
		item.ExpiresAt, item.CreatedAt = item.ExpiresAt.UTC(), item.CreatedAt.UTC()
		return item, err
	})
}

func (store *Identity) Audit(ctx context.Context, session domain.Session, filter domain.MemberFilter) ([]domain.AuditEvent, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT id, actor_id, action, target_id, result, request_id, created_at FROM audit_events
		WHERE org_id = $1 AND ($2 = '' OR action = $2) AND ($3 = '' OR target_id::text = $3)
		AND ($4::timestamptz IS NULL OR created_at >= $4) AND ($5::timestamptz IS NULL OR created_at <= $5)
		AND ($6::timestamptz IS NULL OR (created_at, id) < ($6, NULLIF($7, '')::uuid))
		ORDER BY created_at DESC, id DESC LIMIT $8`, session.Organization, filter.Action, filter.TargetID, nullableTime(filter.From), nullableTime(filter.To), nullableTime(filter.Before), filter.BeforeID, filter.Limit)
	return collect(rows, err, func(row scanner) (domain.AuditEvent, error) {
		var item domain.AuditEvent
		var actor sql.NullString
		err := row.Scan(&item.ID, &actor, &item.Action, &item.TargetID, &item.Result, &item.RequestID, &item.CreatedAt)
		if actor.Valid {
			item.ActorID = &actor.String
		}
		item.CreatedAt = item.CreatedAt.UTC()
		return item, err
	})
}

func (store *Identity) inOrganization(ctx context.Context, org string, work func(*sql.Tx) error) error {
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	var lock string
	if err := transaction.QueryRowContext(ctx, `SELECT id FROM organizations WHERE id = $1 FOR UPDATE`, org).Scan(&lock); err != nil {
		return err
	}
	if err := work(transaction); err != nil {
		return err
	}
	return transaction.Commit()
}

func lockedMembers(ctx context.Context, transaction *sql.Tx, org, actorID, targetID string) (map[string]domain.Account, error) {
	rows, err := transaction.QueryContext(ctx, `SELECT `+accountFields+` FROM accounts account JOIN memberships member ON member.account_id = account.id
		WHERE member.org_id = $1 AND (account.id::text = $2 OR account.id::text = $3) ORDER BY account.id FOR UPDATE OF account, member`, org, actorID, targetID)
	items, err := collect(rows, err, func(row scanner) (domain.Account, error) {
		var account domain.Account
		err := row.Scan(&account.ID, &account.Email, &account.DisplayName, &account.Organization, &account.Role, &account.AuthVersion, &account.PasswordHash, &account.Membership)
		return account, err
	})
	if err != nil {
		return nil, err
	}
	result := make(map[string]domain.Account, len(items))
	for _, account := range items {
		result[account.ID] = account
	}
	return result, nil
}

func lockAdmin(ctx context.Context, transaction *sql.Tx, actor domain.Session, targetID string) (domain.Account, domain.Account, error) {
	accounts, err := lockedMembers(ctx, transaction, actor.Organization, actor.ID, targetID)
	if err != nil {
		return domain.Account{}, domain.Account{}, err
	}
	current := accounts[actor.ID]
	if current.Membership != "active" || current.AuthVersion != actor.AuthVersion {
		return current, domain.Account{}, domain.ErrUnauthenticated
	}
	if !domain.IsAdmin(current.Role) {
		return current, domain.Account{}, domain.ErrForbidden
	}
	target := accounts[targetID]
	if targetID != "" && target.ID == "" {
		return current, target, domain.ErrNotFound
	}
	return current, target, nil
}

func writeAudit(ctx context.Context, transaction *sql.Tx, org, actor, action, target, requestID string) error {
	_, err := transaction.ExecContext(ctx, `INSERT INTO audit_events (org_id, actor_id, action, target_id, result, request_id) VALUES ($1, NULLIF($2, '')::uuid, $3, $4, 'success', $5)`, org, actor, action, target, requestID)
	return err
}

func revokeAccount(ctx context.Context, transaction *sql.Tx, org, account string) error {
	if _, err := transaction.ExecContext(ctx, `UPDATE accounts SET auth_version = auth_version + 1 WHERE id = $1`, account); err != nil {
		return err
	}
	_, err := transaction.ExecContext(ctx, `UPDATE login_sessions SET revoked_at = now() WHERE org_id = $1 AND account_id = $2 AND revoked_at IS NULL`, org, account)
	return err
}

func (store *Identity) ChangeMember(ctx context.Context, actor domain.Session, id, operation, value, requestID string) (domain.Member, error) {
	var updated domain.Member
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		current, target, err := lockAdmin(ctx, transaction, actor, id)
		if err != nil {
			return err
		}
		if !domain.CanManage(current.Role, target.Role) || (operation == "role" && current.Role != "owner") {
			return domain.ErrForbidden
		}
		changes := map[string]string{"display_name": target.DisplayName, "role": target.Role, "state": target.Membership}
		if changes[operation] != value {
			changes[operation] = value
			if _, err := transaction.ExecContext(ctx, `UPDATE memberships SET display_name = $1, role = $2, state = $3, updated_at = now() WHERE org_id = $4 AND account_id = $5`, changes["display_name"], changes["role"], changes["state"], actor.Organization, id); err != nil {
				return err
			}
			if operation == "state" && value == "disabled" {
				if _, err := transaction.ExecContext(ctx, `UPDATE password_resets SET revoked_at = now() WHERE org_id = $1 AND target_account_id = $2 AND consumed_at IS NULL AND revoked_at IS NULL`, actor.Organization, id); err != nil {
					return err
				}
			}
			if operation != "display_name" {
				if err := revokeAccount(ctx, transaction, actor.Organization, id); err != nil {
					return err
				}
			}
			if err := writeAudit(ctx, transaction, actor.Organization, actor.ID, "member."+operation, id, requestID); err != nil {
				return err
			}
		}
		updated, err = readMember(transaction.QueryRowContext(ctx, `SELECT `+memberFields+` FROM memberships member JOIN accounts account ON account.id = member.account_id WHERE member.org_id = $1 AND member.account_id = $2`, actor.Organization, id))
		return err
	})
	return updated, err
}

func (store *Identity) TransferOwnership(ctx context.Context, actor domain.Session, targetID, requestID string) error {
	return store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		current, target, err := lockAdmin(ctx, transaction, actor, targetID)
		if err != nil {
			return err
		}
		if current.Role != "owner" {
			return domain.ErrForbidden
		}
		if !domain.CanManage(current.Role, target.Role) || target.Membership != "active" {
			return domain.ErrConflict
		}
		for _, update := range []struct{ account, role string }{{actor.ID, "admin"}, {targetID, "owner"}} {
			if _, err := transaction.ExecContext(ctx, `UPDATE memberships SET role = $1, updated_at = now() WHERE org_id = $2 AND account_id = $3`, update.role, actor.Organization, update.account); err != nil {
				return err
			}
			if err := revokeAccount(ctx, transaction, actor.Organization, update.account); err != nil {
				return err
			}
		}
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "member.transfer_ownership", targetID, requestID)
	})
}

func readLink(row *sql.Row) (domain.ActionLink, error) {
	var link domain.ActionLink
	err := row.Scan(&link.ID, &link.ExpiresAt)
	link.ExpiresAt = link.ExpiresAt.UTC()
	return link, err
}

func (store *Identity) IssueInvitation(ctx context.Context, actor domain.Session, email string, digest []byte, requestID string) (domain.ActionLink, error) {
	var link domain.ActionLink
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if _, _, err := lockAdmin(ctx, transaction, actor, ""); err != nil {
			return err
		}
		var exists bool
		if err := transaction.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE normalized_email = $1)`, email).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return domain.ErrConflict
		}
		if _, err := transaction.ExecContext(ctx, `UPDATE invitations SET revoked_at = now() WHERE org_id = $1 AND normalized_email = $2 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > now()`, actor.Organization, email); err != nil {
			return err
		}
		created, err := readLink(transaction.QueryRowContext(ctx, `INSERT INTO invitations (org_id, normalized_email, token_digest, expires_at) VALUES ($1, $2, $3, now() + interval '48 hours') RETURNING id, expires_at`, actor.Organization, email, digest))
		if err != nil {
			return err
		}
		link = created
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "invitation.issue", link.ID, requestID)
	})
	return link, err
}

func (store *Identity) RevokeInvitation(ctx context.Context, actor domain.Session, id, requestID string) error {
	return store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if _, _, err := lockAdmin(ctx, transaction, actor, ""); err != nil {
			return err
		}
		var revoked string
		err := transaction.QueryRowContext(ctx, `UPDATE invitations SET revoked_at = now() WHERE org_id = $1 AND id::text = $2 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > now() RETURNING id`, actor.Organization, id).Scan(&revoked)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "invitation.revoke", revoked, requestID)
	})
}

func (store *Identity) IssueReset(ctx context.Context, actor domain.Session, id string, digest []byte, requestID string) (domain.ActionLink, error) {
	var link domain.ActionLink
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		current, target, err := lockAdmin(ctx, transaction, actor, id)
		if err != nil {
			return err
		}
		if !domain.CanManage(current.Role, target.Role) {
			return domain.ErrForbidden
		}
		if target.Membership != "active" {
			return domain.ErrConflict
		}
		if _, err := transaction.ExecContext(ctx, `UPDATE password_resets SET revoked_at = now() WHERE org_id = $1 AND target_account_id = $2 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > now()`, actor.Organization, id); err != nil {
			return err
		}
		link, err = readLink(transaction.QueryRowContext(ctx, `INSERT INTO password_resets (org_id, target_account_id, token_digest, expires_at) VALUES ($1, $2, $3, now() + interval '30 minutes') RETURNING id, expires_at`, actor.Organization, id, digest))
		if err != nil {
			return err
		}
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "password_reset.issue", id, requestID)
	})
	return link, err
}

func (store *Identity) AcceptInvitation(ctx context.Context, digest []byte, name, hash, requestID string) error {
	var org string
	err := store.database.QueryRowContext(ctx, `SELECT org_id FROM invitations WHERE token_digest = $1 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > now()`, digest).Scan(&org)
	if err != nil {
		return linkError(err)
	}
	return store.inOrganization(ctx, org, func(transaction *sql.Tx) error {
		var email string
		if err := transaction.QueryRowContext(ctx, `UPDATE invitations SET consumed_at = now() WHERE org_id = $1 AND token_digest = $2 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > now() RETURNING normalized_email`, org, digest).Scan(&email); err != nil {
			return linkError(err)
		}
		var accountID string
		if err := transaction.QueryRowContext(ctx, `INSERT INTO accounts (normalized_email, password_hash) VALUES ($1, $2) ON CONFLICT DO NOTHING RETURNING id`, email, hash).Scan(&accountID); err != nil {
			return linkError(err)
		}
		if _, err := transaction.ExecContext(ctx, `INSERT INTO memberships (org_id, account_id, display_name, role, state) VALUES ($1, $2, $3, 'member', 'active')`, org, accountID, name); err != nil {
			return err
		}
		return writeAudit(ctx, transaction, org, accountID, "invitation.accept", accountID, requestID)
	})
}

func (store *Identity) ApplyReset(ctx context.Context, digest []byte, hash, requestID string) error {
	var org, id string
	err := store.database.QueryRowContext(ctx, `SELECT org_id, target_account_id FROM password_resets WHERE token_digest = $1 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > now()`, digest).Scan(&org, &id)
	if err != nil {
		return linkError(err)
	}
	return store.inOrganization(ctx, org, func(transaction *sql.Tx) error {
		accounts, err := lockedMembers(ctx, transaction, org, "", id)
		if err != nil {
			return err
		}
		if accounts[id].Membership != "active" {
			return domain.ErrLinkExpired
		}
		var consumed string
		if err := transaction.QueryRowContext(ctx, `UPDATE password_resets SET consumed_at = now() WHERE org_id = $1 AND token_digest = $2 AND target_account_id = $3 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > now() RETURNING id`, org, digest, id).Scan(&consumed); err != nil {
			return linkError(err)
		}
		if _, err := transaction.ExecContext(ctx, `UPDATE accounts SET password_hash = $1 WHERE id = $2`, hash, id); err != nil {
			return err
		}
		if err := revokeAccount(ctx, transaction, org, id); err != nil {
			return err
		}
		return writeAudit(ctx, transaction, org, id, "password_reset.consume", id, requestID)
	})
}

func linkError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrLinkExpired
	}
	return err
}
