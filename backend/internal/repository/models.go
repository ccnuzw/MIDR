package repository

import (
	"context"
	"database/sql"
	"errors"

	"midr/backend/internal/domain"
)

const channelFields = `revision.id, channel.channel_key, revision.revision, revision.adapter_id, revision.adapter_version, revision.endpoint_ref, revision.credential_ref, revision.timeout_ms, channel.enabled`
const modelFields = `model.id, model.alias, model.revision, model.channel_revision_id, model.upstream_model, model.max_output_tokens, coalesce(model.id = alias.active_revision_id, false)`

func channelTargets(channel *domain.Channel) []any {
	return []any{&channel.ID, &channel.Key, &channel.Revision, &channel.AdapterID, &channel.AdapterVersion, &channel.EndpointRef, &channel.CredentialRef, &channel.TimeoutMS, &channel.Enabled}
}

func modelTargets(model *domain.Model) []any {
	return []any{&model.ID, &model.Alias, &model.Revision, &model.ChannelRevisionID, &model.UpstreamModel, &model.MaxOutputTokens, &model.Active}
}

func (store *Identity) Channels(ctx context.Context, org string) ([]domain.Channel, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT `+channelFields+` FROM provider_channels channel JOIN provider_channel_revisions revision ON revision.channel_id = channel.id WHERE channel.org_id = $1 ORDER BY channel.channel_key, revision.revision DESC`, org)
	return collect(rows, err, func(row scanner) (domain.Channel, error) {
		var channel domain.Channel
		err := row.Scan(channelTargets(&channel)...)
		return channel, err
	})
}

func (store *Identity) Models(ctx context.Context, org string) ([]domain.Model, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT `+modelFields+`, test.id, test.state, test.error_code, test.latency_ms, test.request_id
		FROM model_revisions model JOIN model_aliases alias ON (alias.org_id, alias.alias) = (model.org_id, model.alias)
		LEFT JOIN LATERAL (SELECT id, state, error_code, latency_ms, request_id FROM model_test_runs WHERE org_id = model.org_id AND model_revision_id = model.id ORDER BY created_at DESC, id DESC LIMIT 1) test ON true
		WHERE model.org_id = $1 ORDER BY model.alias, model.revision DESC`, org)
	return collect(rows, err, func(row scanner) (domain.Model, error) {
		var model domain.Model
		var id, state, code, requestID sql.NullString
		var latency sql.NullInt64
		err := row.Scan(append(modelTargets(&model), &id, &state, &code, &latency, &requestID)...)
		model.ValidationState = "draft"
		if id.Valid {
			model.ValidationState = state.String
			model.LastTest = &domain.ModelTest{ID: id.String, State: state.String, ErrorCode: code.String, LatencyMS: latency.Int64, RequestID: requestID.String}
		}
		return model, err
	})
}

func withOwner(ctx context.Context, transaction *sql.Tx, actor domain.Session) error {
	current, _, err := lockAdmin(ctx, transaction, actor, "")
	if err == nil && current.Role != "owner" {
		return domain.ErrForbidden
	}
	return err
}

func (store *Identity) AddChannel(ctx context.Context, actor domain.Session, channel domain.Channel, requestID string) (domain.Channel, error) {
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if err := withOwner(ctx, transaction, actor); err != nil {
			return err
		}
		var id string
		if err := transaction.QueryRowContext(ctx, `INSERT INTO provider_channels (org_id, channel_key) VALUES ($1, $2) ON CONFLICT (org_id, channel_key) DO UPDATE SET channel_key = excluded.channel_key RETURNING id, enabled`, actor.Organization, channel.Key).Scan(&id, &channel.Enabled); err != nil {
			return err
		}
		if err := transaction.QueryRowContext(ctx, `INSERT INTO provider_channel_revisions (org_id, channel_id, revision, adapter_id, adapter_version, endpoint_ref, credential_ref, timeout_ms)
			VALUES ($1, $2, (SELECT coalesce(max(revision),0)+1 FROM provider_channel_revisions WHERE channel_id=$2), $3,$4,$5,$6,$7) RETURNING id, revision`,
			actor.Organization, id, channel.AdapterID, channel.AdapterVersion, channel.EndpointRef, channel.CredentialRef, channel.TimeoutMS).Scan(&channel.ID, &channel.Revision); err != nil {
			return err
		}
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "provider.channel_revision", channel.ID, requestID)
	})
	return channel, err
}

func (store *Identity) ChannelState(ctx context.Context, actor domain.Session, key string, enabled bool, requestID string) error {
	return store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if err := withOwner(ctx, transaction, actor); err != nil {
			return err
		}
		var id string
		err := transaction.QueryRowContext(ctx, `UPDATE provider_channels SET enabled=$1 WHERE org_id=$2 AND channel_key=$3 RETURNING id`, enabled, actor.Organization, key).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "provider.channel_state", id, requestID)
	})
}

func (store *Identity) AddModel(ctx context.Context, actor domain.Session, model domain.Model, requestID string) (domain.Model, error) {
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if err := withOwner(ctx, transaction, actor); err != nil {
			return err
		}
		var channelID string
		if err := transaction.QueryRowContext(ctx, `SELECT id FROM provider_channel_revisions WHERE org_id=$1 AND id::text=$2`, actor.Organization, model.ChannelRevisionID).Scan(&channelID); errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		} else if err != nil {
			return err
		}
		if _, err := transaction.ExecContext(ctx, `INSERT INTO model_aliases (org_id, alias) VALUES ($1,$2) ON CONFLICT DO NOTHING`, actor.Organization, model.Alias); err != nil {
			return err
		}
		if err := transaction.QueryRowContext(ctx, `INSERT INTO model_revisions (org_id, alias, revision, channel_revision_id, upstream_model, max_output_tokens)
			VALUES ($1, $2, (SELECT coalesce(max(revision),0)+1 FROM model_revisions WHERE org_id=$1 AND alias=$2), $3,$4,$5) RETURNING id, revision`,
			actor.Organization, model.Alias, channelID, model.UpstreamModel, model.MaxOutputTokens).Scan(&model.ID, &model.Revision); err != nil {
			return err
		}
		model.ValidationState = "draft"
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "provider.model_revision", model.ID, requestID)
	})
	return model, err
}

const snapshotQuery = `SELECT ` + modelFields + `, ` + channelFields + `
	FROM model_revisions model JOIN model_aliases alias ON (alias.org_id, alias.alias) = (model.org_id, model.alias)
	JOIN provider_channel_revisions revision ON (revision.org_id, revision.id) = (model.org_id, model.channel_revision_id)
	JOIN provider_channels channel ON channel.id = revision.channel_id WHERE model.org_id = $1`

func readSnapshot(row *sql.Row) (domain.ModelSnapshot, error) {
	var snapshot domain.ModelSnapshot
	err := row.Scan(append(modelTargets(&snapshot.Model), channelTargets(&snapshot.Channel)...)...)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return snapshot, err
}

func (store *Identity) Snapshot(ctx context.Context, org, id string) (domain.ModelSnapshot, error) {
	return readSnapshot(store.database.QueryRowContext(ctx, snapshotQuery+` AND model.id::text = $2`, org, id))
}

func (store *Identity) MemberAuthorized(ctx context.Context, org, account string, version int64) (bool, error) {
	var permitted bool
	err := store.database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM memberships member JOIN accounts account ON account.id=member.account_id WHERE member.org_id::text=$1 AND account.id::text=$2 AND member.state='active' AND account.auth_version=$3)`, org, account, version).Scan(&permitted)
	return permitted, err
}

func (store *Identity) ResolveModel(ctx context.Context, actor domain.Session, alias string) (domain.ModelSnapshot, error) {
	var allowed, exists bool
	var active sql.NullString
	var enabled sql.NullBool
	err := store.database.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM memberships member JOIN accounts account ON account.id=member.account_id WHERE member.org_id=$1 AND account.id=$2 AND member.state='active' AND account.auth_version=$3),
		model_alias.alias IS NOT NULL, model_alias.active_revision_id, channel.enabled
		FROM (SELECT 1) anchor
		LEFT JOIN model_aliases model_alias ON model_alias.org_id=$1 AND model_alias.alias=$4
		LEFT JOIN model_revisions model ON model.id=model_alias.active_revision_id
		LEFT JOIN provider_channel_revisions revision ON revision.id=model.channel_revision_id
		LEFT JOIN provider_channels channel ON channel.id=revision.channel_id`, actor.Organization, actor.ID, actor.AuthVersion, alias).Scan(&allowed, &exists, &active, &enabled)
	if err != nil {
		return domain.ModelSnapshot{}, err
	}
	if !allowed {
		return domain.ModelSnapshot{}, domain.ErrForbidden
	}
	if !exists {
		return domain.ModelSnapshot{}, domain.ErrNotFound
	}
	if !active.Valid || !enabled.Bool {
		return domain.ModelSnapshot{}, domain.ErrConflict
	}
	return store.Snapshot(ctx, actor.Organization, active.String)
}

func (store *Identity) Options(ctx context.Context, org string) ([]domain.ModelOption, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT alias.alias, revision.adapter_id FROM model_aliases alias JOIN model_revisions model ON model.id=alias.active_revision_id JOIN provider_channel_revisions revision ON revision.id=model.channel_revision_id JOIN provider_channels channel ON channel.id=revision.channel_id WHERE alias.org_id=$1 AND channel.enabled ORDER BY alias.alias`, org)
	return collect(rows, err, func(row scanner) (domain.ModelOption, error) {
		var item domain.ModelOption
		err := row.Scan(&item.Alias, &item.AdapterID)
		item.Label = item.Alias
		return item, err
	})
}

func (store *Identity) RecordModelTest(ctx context.Context, actor domain.Session, id string, result domain.ModelTest) (domain.ModelTest, error) {
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if err := withOwner(ctx, transaction, actor); err != nil {
			return err
		}
		if err := transaction.QueryRowContext(ctx, `INSERT INTO model_test_runs (org_id, model_revision_id, state, error_code, latency_ms, request_id) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, actor.Organization, id, result.State, result.ErrorCode, result.LatencyMS, result.RequestID).Scan(&result.ID); err != nil {
			return err
		}
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "provider.model_test", id, result.RequestID)
	})
	return result, err
}

func (store *Identity) ActivateModel(ctx context.Context, actor domain.Session, alias, revision, expected, requestID string) error {
	return store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if err := withOwner(ctx, transaction, actor); err != nil {
			return err
		}
		var active sql.NullString
		err := transaction.QueryRowContext(ctx, `SELECT active_revision_id FROM model_aliases WHERE org_id=$1 AND alias=$2 FOR UPDATE`, actor.Organization, alias).Scan(&active)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if active.String != expected {
			return domain.ErrConflict
		}
		if revision != "" {
			var valid bool
			err := transaction.QueryRowContext(ctx, `SELECT channel.enabled AND EXISTS (SELECT 1 FROM model_test_runs test WHERE test.org_id=model.org_id AND test.model_revision_id=model.id AND test.state='passed')
				FROM model_revisions model JOIN provider_channel_revisions config ON config.id=model.channel_revision_id JOIN provider_channels channel ON channel.id=config.channel_id
				WHERE model.org_id=$1 AND model.alias=$2 AND model.id::text=$3`, actor.Organization, alias, revision).Scan(&valid)
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			if err != nil {
				return err
			}
			if !valid {
				return domain.ErrConflict
			}
		}
		if _, err := transaction.ExecContext(ctx, `UPDATE model_aliases SET active_revision_id=NULLIF($1,'')::uuid WHERE org_id=$2 AND alias=$3`, revision, actor.Organization, alias); err != nil {
			return err
		}
		target := revision
		if target == "" {
			target = active.String
		}
		if target == "" {
			return nil
		}
		return writeAudit(ctx, transaction, actor.Organization, actor.ID, "provider.model_active", target, requestID)
	})
}
