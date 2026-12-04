CREATE TABLE invitations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL REFERENCES organizations(id),
    normalized_email text NOT NULL,
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    revoked_at timestamptz
);

CREATE INDEX invitations_by_organization ON invitations (org_id, created_at DESC, id DESC);
CREATE INDEX invitations_by_email ON invitations (org_id, normalized_email) WHERE consumed_at IS NULL AND revoked_at IS NULL;

CREATE TABLE password_resets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL,
    target_account_id uuid NOT NULL,
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    revoked_at timestamptz,
    FOREIGN KEY (org_id, target_account_id) REFERENCES memberships(org_id, account_id)
);

CREATE INDEX password_resets_by_account ON password_resets (org_id, target_account_id) WHERE consumed_at IS NULL AND revoked_at IS NULL;

CREATE TABLE audit_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL REFERENCES organizations(id),
    actor_id uuid,
    action text NOT NULL,
    target_id uuid NOT NULL,
    result text NOT NULL CHECK (result IN ('success')),
    request_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (org_id, actor_id) REFERENCES memberships(org_id, account_id)
);

CREATE INDEX audit_events_by_organization ON audit_events (org_id, created_at DESC, id DESC);
CREATE INDEX audit_events_by_target ON audit_events (org_id, target_id, created_at DESC, id DESC);
