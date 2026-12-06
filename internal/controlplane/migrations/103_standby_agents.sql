CREATE TABLE IF NOT EXISTS standby_agents (
    id text PRIMARY KEY,
    workspace_id text NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    owner_account_id text NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    provider text NOT NULL CHECK (provider IN ('claude')),
    name text NOT NULL,
    sandbox_id text REFERENCES sandboxes(id) ON DELETE SET NULL,
    status text NOT NULL CHECK (status IN ('pending_cli','provisioning','installing','awaiting_login','verifying','freezing','frozen','waking','running','auth_expired','failed')),
    status_detail text NOT NULL DEFAULT '',
    setup_code_hash bytea,
    setup_code_expires_at timestamptz,
    setup_token_hash bytea,
    setup_token_expires_at timestamptz,
    verified_at timestamptz,
    last_used_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS standby_agents_workspace_idx ON standby_agents(workspace_id, created_at DESC, id);
CREATE INDEX IF NOT EXISTS standby_agents_setup_code_idx ON standby_agents(setup_code_hash) WHERE setup_code_hash IS NOT NULL;
CREATE INDEX IF NOT EXISTS standby_agents_setup_token_idx ON standby_agents(setup_token_hash) WHERE setup_token_hash IS NOT NULL;
