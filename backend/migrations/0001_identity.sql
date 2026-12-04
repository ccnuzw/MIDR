CREATE TABLE organizations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX organizations_singleton ON organizations ((true));

CREATE TABLE accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    normalized_email text NOT NULL UNIQUE CHECK (normalized_email = lower(btrim(normalized_email))),
    password_hash text NOT NULL,
    auth_version bigint NOT NULL DEFAULT 1 CHECK (auth_version > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE memberships (
    org_id uuid NOT NULL REFERENCES organizations(id),
    account_id uuid NOT NULL REFERENCES accounts(id),
    display_name text NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 80),
    role text NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    state text NOT NULL CHECK (state IN ('active', 'disabled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, account_id)
);

CREATE UNIQUE INDEX memberships_active_owner ON memberships (org_id) WHERE role = 'owner' AND state = 'active';
