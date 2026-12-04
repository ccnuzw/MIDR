package repository

import (
	"context"
	"database/sql"
	"errors"

	"midr/backend/internal/domain"
)

const mediaSession = `FROM login_sessions session JOIN accounts account ON account.id=session.account_id
	JOIN memberships member ON (member.org_id, member.account_id)=(session.org_id, session.account_id)
	WHERE session.org_id=$1 AND session.account_id=$2 AND session.id=$3 AND session.auth_version=$4
	AND account.auth_version=$4 AND member.state='active' AND session.revoked_at IS NULL
	AND session.expires_at>clock_timestamp() AND session.last_seen_at>clock_timestamp()-interval '30 minutes'`

func mediaActor(actor domain.Session) []any {
	return []any{actor.Organization, actor.ID, actor.SessionID, actor.AuthVersion}
}

func (store *Identity) PublishMedia(ctx context.Context, actor domain.Session, model domain.ModelSnapshot, content domain.MediaContent) (domain.MediaAsset, error) {
	asset := domain.MediaAsset{Model: model.Alias, MIME: content.MIME, Size: len(content.Bytes)}
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		members, err := lockedMembers(ctx, transaction, actor.Organization, actor.ID, "")
		if err != nil {
			return err
		}
		member := members[actor.ID]
		if member.Membership != "active" || member.AuthVersion != actor.AuthVersion {
			return domain.ErrUnauthenticated
		}
		var sessionID string
		err = transaction.QueryRowContext(ctx, `SELECT session.id `+mediaSession+` FOR SHARE OF session`, mediaActor(actor)...).Scan(&sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrUnauthenticated
		}
		if err != nil {
			return err
		}
		var configured bool
		err = transaction.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM model_aliases alias JOIN model_revisions model ON model.id=alias.active_revision_id
			JOIN provider_channel_revisions revision ON revision.id=model.channel_revision_id JOIN provider_channels channel ON channel.id=revision.channel_id
			WHERE alias.org_id=$1 AND alias.alias=$2 AND model.id=$3 AND channel.enabled)`, actor.Organization, model.Alias, model.ID).Scan(&configured)
		if err != nil {
			return err
		}
		if !configured {
			return domain.ErrConflict
		}
		return transaction.QueryRowContext(ctx, `INSERT INTO media_assets (org_id, creator_id, model_revision_id, mime, content)
			VALUES ($1,$2,$3,$4,$5) RETURNING id, created_at, expires_at`,
			actor.Organization, actor.ID, model.ID, content.MIME, content.Bytes).Scan(&asset.ID, &asset.CreatedAt, &asset.ExpiresAt)
	})
	if err != nil {
		return domain.MediaAsset{}, err
	}
	return asset, nil
}

const mediaScope = `asset.org_id=$1 AND asset.creator_id=$2 AND asset.expires_at>clock_timestamp() AND EXISTS (SELECT 1 ` + mediaSession + `)`

func (store *Identity) ListMedia(ctx context.Context, actor domain.Session) ([]domain.MediaAsset, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT asset.id, model.alias, asset.mime, octet_length(asset.content), asset.created_at, asset.expires_at
		FROM media_assets asset JOIN model_revisions model ON model.id=asset.model_revision_id WHERE `+mediaScope+`
		ORDER BY asset.created_at DESC, asset.id DESC LIMIT 50`, mediaActor(actor)...)
	return collect(rows, err, func(row scanner) (domain.MediaAsset, error) {
		var asset domain.MediaAsset
		err := row.Scan(&asset.ID, &asset.Model, &asset.MIME, &asset.Size, &asset.CreatedAt, &asset.ExpiresAt)
		return asset, err
	})
}

func (store *Identity) ReadMedia(ctx context.Context, actor domain.Session, id string) (domain.MediaContent, error) {
	var result domain.MediaContent
	err := store.database.QueryRowContext(ctx, `SELECT asset.mime, asset.content FROM media_assets asset WHERE `+mediaScope+` AND asset.id=$5`, append(mediaActor(actor), id)...).Scan(&result.MIME, &result.Bytes)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return result, err
}

func (store *Identity) DeleteMedia(ctx context.Context, actor domain.Session, id string) error {
	var deleted string
	err := store.database.QueryRowContext(ctx, `DELETE FROM media_assets asset WHERE `+mediaScope+` AND asset.id=$5 RETURNING asset.id`, append(mediaActor(actor), id)...).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func (store *Identity) PurgeExpiredMedia(ctx context.Context) (int64, error) {
	result, err := store.database.ExecContext(ctx, `WITH expired AS (
		SELECT id FROM media_assets WHERE expires_at<=now() ORDER BY expires_at LIMIT 200 FOR UPDATE SKIP LOCKED
	) DELETE FROM media_assets asset USING expired WHERE asset.id=expired.id`)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
