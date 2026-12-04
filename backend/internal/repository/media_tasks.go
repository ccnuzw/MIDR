package repository

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"midr/backend/internal/domain"
)

const taskFields = `task.id, task.model_alias, task.state, task.error_code, coalesce(task.asset_id::text,''),
	coalesce((SELECT mime FROM media_assets WHERE id=task.asset_id),''), task.created_at, task.updated_at`

func taskTargets(task *domain.MediaTask) []any {
	return []any{&task.ID, &task.Model, &task.State, &task.ErrorCode, &task.AssetID, &task.AssetMIME, &task.CreatedAt, &task.UpdatedAt}
}

func scanTask(row scanner) (domain.MediaTask, error) {
	var task domain.MediaTask
	err := row.Scan(taskTargets(&task)...)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return task, err
}

func currentMediaSession(ctx context.Context, transaction *sql.Tx, actor domain.Session) error {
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
	return err
}

func (store *Identity) EnqueueMediaTask(ctx context.Context, actor domain.Session, alias, prompt, key string, inputHash []byte, approved func(domain.Channel) bool) (domain.MediaTask, error) {
	var task domain.MediaTask
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if err := currentMediaSession(ctx, transaction, actor); err != nil {
			return err
		}
		var savedHash []byte
		err := transaction.QueryRowContext(ctx, `SELECT `+taskFields+`,task.input_hash FROM media_tasks task WHERE org_id=$1 AND creator_id=$2 AND idempotency_key=$3`, actor.Organization, actor.ID, key).Scan(append(taskTargets(&task), &savedHash)...)
		if err == nil {
			if !bytes.Equal(inputHash, savedHash) {
				return domain.ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		model, err := readSnapshot(transaction.QueryRowContext(ctx, snapshotQuery+` AND model.alias=$2 AND model.id=alias.active_revision_id`, actor.Organization, alias))
		if err != nil {
			return err
		}
		if !model.Channel.Enabled || !approved(model.Channel) {
			return domain.ErrConflict
		}
		var organizationTotal, accountTotal int
		err = transaction.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER (WHERE creator_id=$2) FROM media_tasks WHERE org_id=$1 AND state IN ('queued','submitting','polling')`, actor.Organization, actor.ID).Scan(&organizationTotal, &accountTotal)
		if err != nil {
			return err
		}
		if organizationTotal >= 24 || accountTotal >= 3 {
			return domain.ErrMediaQueueFull
		}
		task, err = scanTask(transaction.QueryRowContext(ctx, `INSERT INTO media_tasks AS task (org_id,creator_id,session_id,auth_version,model_revision_id,model_alias,idempotency_key,input_hash,prompt,state)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'queued') RETURNING `+taskFields,
			actor.Organization, actor.ID, actor.SessionID, actor.AuthVersion, model.ID, alias, key, inputHash, prompt))
		return err
	})
	return task, err
}

func (store *Identity) MediaTasks(ctx context.Context, actor domain.Session) ([]domain.MediaTask, error) {
	rows, err := store.database.QueryContext(ctx, `SELECT `+taskFields+` FROM media_tasks task WHERE org_id=$1 AND creator_id=$2 ORDER BY created_at DESC,id DESC LIMIT 50`, actor.Organization, actor.ID)
	return collect(rows, err, scanTask)
}

func (store *Identity) MediaTask(ctx context.Context, actor domain.Session, id string) (domain.MediaTask, error) {
	return scanTask(store.database.QueryRowContext(ctx, `SELECT `+taskFields+` FROM media_tasks task WHERE org_id=$1 AND creator_id=$2 AND id=$3`, actor.Organization, actor.ID, id))
}

func (store *Identity) CancelMediaTask(ctx context.Context, actor domain.Session, id string) (domain.MediaTask, error) {
	var task domain.MediaTask
	err := store.inOrganization(ctx, actor.Organization, func(transaction *sql.Tx) error {
		if err := currentMediaSession(ctx, transaction, actor); err != nil {
			return err
		}
		current, err := scanTask(transaction.QueryRowContext(ctx, `SELECT `+taskFields+` FROM media_tasks task WHERE org_id=$1 AND creator_id=$2 AND id=$3 FOR UPDATE`, actor.Organization, actor.ID, id))
		if err != nil {
			return err
		}
		task = current
		if task.State == "cancelled" {
			return nil
		}
		if !domain.Fits(task.State, "queued", "submitting", "polling") {
			return domain.ErrConflict
		}
		task, err = scanTask(transaction.QueryRowContext(ctx, `UPDATE media_tasks task SET state='cancelled', prompt='', upstream_id='', lease_token=NULL, lease_until=NULL, updated_at=clock_timestamp() WHERE id=$1 RETURNING `+taskFields, id))
		return err
	})
	return task, err
}

func (store *Identity) ReapMediaTasks(ctx context.Context) error {
	_, err := store.database.ExecContext(ctx, `WITH expired AS (
		SELECT id FROM media_tasks WHERE (state='submitting' AND (lease_until<=now() OR deadline<=now()))
		OR (state IN ('queued','polling') AND deadline<=now()) LIMIT 200 FOR UPDATE SKIP LOCKED
	) UPDATE media_tasks task SET state=CASE WHEN state='submitting' THEN 'unknown' ELSE 'failed' END,
		error_code=CASE WHEN state='submitting' THEN 'SUBMISSION_UNKNOWN' ELSE 'TASK_TIMEOUT' END,
		prompt='', upstream_id='', lease_token=NULL, lease_until=NULL, updated_at=clock_timestamp() FROM expired WHERE task.id=expired.id`)
	return err
}

func (store *Identity) PurgeMediaTasks(ctx context.Context) error {
	_, err := store.database.ExecContext(ctx, `WITH expired AS (
		SELECT id FROM media_tasks WHERE state IN ('succeeded','failed','cancelled','unknown') AND updated_at<=now()-interval '7 days'
		LIMIT 200 FOR UPDATE SKIP LOCKED
	) DELETE FROM media_tasks task USING expired WHERE task.id=expired.id`)
	return err
}

func (store *Identity) ClaimMediaTask(ctx context.Context) (domain.MediaTaskWork, error) {
	var work domain.MediaTaskWork
	row := store.database.QueryRowContext(ctx, `WITH candidate AS (
		SELECT id FROM media_tasks WHERE state IN ('queued','polling') AND due_at<=now() AND deadline>now()
		AND (lease_until IS NULL OR lease_until<=now()) ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED
	) UPDATE media_tasks task SET state=CASE WHEN task.state='queued' THEN 'submitting' ELSE task.state END,
		lease_token=gen_random_uuid(), lease_until=clock_timestamp()+interval '45 seconds', updated_at=clock_timestamp()
		FROM candidate WHERE task.id=candidate.id RETURNING `+taskFields+`,task.org_id,task.creator_id,task.session_id,task.auth_version,
		task.model_revision_id,task.prompt,task.upstream_id,task.lease_token,task.polls,task.deadline`)
	err := row.Scan(append(taskTargets(&work.MediaTask), &work.Actor.Organization, &work.Actor.ID, &work.Actor.SessionID, &work.Actor.AuthVersion,
		&work.RevisionID, &work.Prompt, &work.UpstreamID, &work.Lease, &work.Polls, &work.Deadline)...)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return work, err
}

func (store *Identity) MediaWorkAuthorized(ctx context.Context, work domain.MediaTaskWork) (bool, error) {
	var active bool
	err := store.database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 `+mediaSession+`) AND EXISTS
		(SELECT 1 FROM media_tasks WHERE id=$5 AND lease_token=$6 AND lease_until>clock_timestamp() AND deadline>clock_timestamp())`,
		append(mediaActor(work.Actor), work.ID, work.Lease)...).Scan(&active)
	return active, err
}

func (store *Identity) UpdateMediaTask(ctx context.Context, work domain.MediaTaskWork, step domain.MediaTaskStep) error {
	_, err := store.database.ExecContext(ctx, `UPDATE media_tasks SET state=$3,error_code=$4,upstream_id=$5,prompt='',
		due_at=clock_timestamp()+$6*interval '1 millisecond',polls=polls+CASE WHEN state='polling' THEN 1 ELSE 0 END,
		lease_token=NULL,lease_until=NULL,updated_at=clock_timestamp()
		WHERE id=$1 AND lease_token=$2 AND lease_until>clock_timestamp() AND deadline>clock_timestamp()`,
		work.ID, work.Lease, step.State, step.ErrorCode, step.UpstreamID, step.Delay.Milliseconds())
	return err
}

func (store *Identity) PublishMediaTask(ctx context.Context, work domain.MediaTaskWork, content domain.MediaContent) error {
	return store.inOrganization(ctx, work.Actor.Organization, func(transaction *sql.Tx) error {
		if err := currentMediaSession(ctx, transaction, work.Actor); err != nil {
			return err
		}
		var lockedID string
		err := transaction.QueryRowContext(ctx, `SELECT task.id FROM media_tasks task JOIN model_revisions model ON model.id=task.model_revision_id
			JOIN provider_channel_revisions revision ON revision.id=model.channel_revision_id JOIN provider_channels channel ON channel.id=revision.channel_id
			WHERE task.id=$1 AND task.lease_token=$2 AND task.state='polling' AND task.lease_until>clock_timestamp()
			AND task.deadline>clock_timestamp() AND channel.enabled FOR UPDATE OF task`, work.ID, work.Lease).Scan(&lockedID)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrConflict
		}
		if err != nil {
			return err
		}
		var assetID string
		err = transaction.QueryRowContext(ctx, `INSERT INTO media_assets (org_id,creator_id,model_revision_id,mime,content)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, work.Actor.Organization, work.Actor.ID, work.RevisionID, content.MIME, content.Bytes).Scan(&assetID)
		if err != nil {
			return err
		}
		result, err := transaction.ExecContext(ctx, `UPDATE media_tasks SET state='succeeded',asset_id=$2,upstream_id='',lease_token=NULL,lease_until=NULL,
			updated_at=clock_timestamp() WHERE id=$1 AND deadline>clock_timestamp() AND lease_until>clock_timestamp()`, lockedID, assetID)
		if err != nil {
			return err
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return domain.ErrConflict
		}
		return nil
	})
}
