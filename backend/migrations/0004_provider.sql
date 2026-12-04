CREATE TABLE provider_channels (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL REFERENCES organizations(id),
    channel_key text NOT NULL,
    enabled boolean NOT NULL DEFAULT false,
    UNIQUE (org_id, channel_key),
    UNIQUE (org_id, id)
);

CREATE TABLE provider_channel_revisions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL,
    channel_id uuid NOT NULL,
    revision integer NOT NULL,
    adapter_id text NOT NULL,
    adapter_version text NOT NULL,
    endpoint_ref text NOT NULL,
    credential_ref text NOT NULL,
    timeout_ms integer NOT NULL CHECK (timeout_ms BETWEEN 100 AND 120000),
    FOREIGN KEY (org_id, channel_id) REFERENCES provider_channels(org_id, id),
    UNIQUE (org_id, id),
    UNIQUE (channel_id, revision)
);

CREATE TABLE model_aliases (
    org_id uuid NOT NULL REFERENCES organizations(id),
    alias text NOT NULL,
    active_revision_id uuid,
    PRIMARY KEY (org_id, alias)
);

CREATE TABLE model_revisions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL,
    alias text NOT NULL,
    revision integer NOT NULL,
    channel_revision_id uuid NOT NULL,
    upstream_model text NOT NULL,
    max_output_tokens integer NOT NULL CHECK (max_output_tokens BETWEEN 1 AND 32768),
    FOREIGN KEY (org_id, alias) REFERENCES model_aliases(org_id, alias),
    FOREIGN KEY (org_id, channel_revision_id) REFERENCES provider_channel_revisions(org_id, id),
    UNIQUE (org_id, alias, id),
    UNIQUE (org_id, id),
    UNIQUE (org_id, alias, revision)
);

ALTER TABLE model_aliases ADD FOREIGN KEY (org_id, alias, active_revision_id) REFERENCES model_revisions(org_id, alias, id);

CREATE TABLE model_test_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL,
    model_revision_id uuid NOT NULL,
    state text NOT NULL CHECK (state IN ('passed', 'failed')),
    error_code text NOT NULL DEFAULT '',
    latency_ms bigint NOT NULL,
    request_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (org_id, model_revision_id) REFERENCES model_revisions(org_id, id)
);

CREATE INDEX model_test_runs_by_revision ON model_test_runs (org_id, model_revision_id, created_at DESC, id DESC);
