CREATE TABLE media_tasks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL,
    creator_id uuid NOT NULL,
    session_id uuid NOT NULL,
    auth_version bigint NOT NULL,
    model_revision_id uuid NOT NULL,
    model_alias text NOT NULL,
    idempotency_key text NOT NULL,
    input_hash bytea NOT NULL CHECK (octet_length(input_hash)=32),
    prompt text NOT NULL,
    state text NOT NULL CHECK (state IN ('queued','submitting','polling','succeeded','failed','cancelled','unknown')),
    error_code text NOT NULL DEFAULT '',
    upstream_id text NOT NULL DEFAULT '',
    asset_id uuid REFERENCES media_assets(id) ON DELETE SET NULL,
    lease_token uuid,
    lease_until timestamptz,
    polls integer NOT NULL DEFAULT 0,
    due_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    deadline timestamptz NOT NULL DEFAULT (clock_timestamp() + interval '15 minutes'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (org_id, creator_id, idempotency_key),
    FOREIGN KEY (org_id, creator_id) REFERENCES memberships(org_id, account_id),
    FOREIGN KEY (org_id, model_revision_id) REFERENCES model_revisions(org_id, id),
    CHECK ((lease_token IS NULL) = (lease_until IS NULL)),
    CHECK (state <> 'polling' OR upstream_id <> '')
);

CREATE INDEX media_tasks_creator ON media_tasks (org_id, creator_id, created_at DESC, id DESC);
CREATE INDEX media_tasks_due ON media_tasks (due_at, id) WHERE state IN ('queued','polling');
CREATE INDEX media_tasks_active ON media_tasks (org_id, creator_id) WHERE state IN ('queued','submitting','polling');
CREATE INDEX media_tasks_expiry ON media_tasks (updated_at) WHERE state IN ('succeeded','failed','cancelled','unknown');
