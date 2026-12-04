CREATE TABLE login_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL,
    org_id uuid NOT NULL,
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    auth_version bigint NOT NULL CHECK (auth_version > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    FOREIGN KEY (org_id, account_id) REFERENCES memberships(org_id, account_id)
);

CREATE INDEX login_sessions_by_account ON login_sessions (org_id, account_id, created_at DESC, id DESC);
