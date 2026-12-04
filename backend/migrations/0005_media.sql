CREATE TABLE media_assets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL,
    creator_id uuid NOT NULL,
    model_revision_id uuid NOT NULL,
    mime text NOT NULL CHECK (mime IN ('image/png', 'image/jpeg', 'audio/mpeg')),
    content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 8388608),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT (clock_timestamp() + interval '7 days'),
    FOREIGN KEY (org_id, creator_id) REFERENCES memberships(org_id, account_id),
    FOREIGN KEY (org_id, model_revision_id) REFERENCES model_revisions(org_id, id)
);

CREATE INDEX media_assets_by_creator ON media_assets (org_id, creator_id, created_at DESC, id DESC);
CREATE INDEX media_assets_by_expiry ON media_assets (expires_at);
