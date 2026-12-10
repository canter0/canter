-- Signup binds each account to the personal workspace created with it. The
-- association is written only by the signup paths; it is never guessed from
-- workspace names or membership order.
CREATE TABLE IF NOT EXISTS account_personal_workspaces (
  account_id text PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
  workspace_id text NOT NULL UNIQUE REFERENCES workspaces(id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now()
);

-- OAuth-device-style CLI sign-in requests. A browser session binds the
-- account, session and personal workspace; the CLI redeems exactly once with
-- its device secret. Only secret and code hashes/derived values are stored.
CREATE TABLE IF NOT EXISTS cli_device_requests (
  id text PRIMARY KEY,
  device_secret_hash bytea NOT NULL UNIQUE CHECK (octet_length(device_secret_hash)=32),
  user_code text NOT NULL UNIQUE,
  state text NOT NULL CHECK (state IN ('pending_identity','pending_card','ready','denied','expired','redeemed')),
  account_id text REFERENCES accounts(id) ON DELETE CASCADE,
  session_id text REFERENCES human_sessions(id) ON DELETE SET NULL,
  workspace_id text REFERENCES workspaces(id) ON DELETE CASCADE,
  auth_version bigint,
  approved_at timestamptz,
  denied_at timestamptz,
  redeemed_at timestamptz,
  -- Automatic same-machine handoff: callback_port=0 marks the manual
  -- code-entry flow. An automatic request registers a literal loopback
  -- callback (port/state chosen by the CLI) plus an independently generated
  -- one-time browser code; the code lives at most the request TTL and is
  -- cleared on redemption, denial and expiry.
  callback_port integer NOT NULL DEFAULT 0,
  callback_state text NOT NULL DEFAULT '',
  callback_code text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (expires_at > created_at),
  CHECK ((callback_port = 0 AND callback_state = '' AND callback_code = '')
      OR (callback_port BETWEEN 1024 AND 65535 AND length(callback_state) = 43
          AND (callback_code = '' OR length(callback_code) = 43)))
);
CREATE INDEX IF NOT EXISTS cli_device_requests_account_idx ON cli_device_requests(account_id,created_at DESC,id);
CREATE INDEX IF NOT EXISTS cli_device_requests_expiry_idx ON cli_device_requests(expires_at);

-- Dedicated human CLI credentials. Scoped reads only; never a browser cookie,
-- agent token, personal API key or SSH credential.
CREATE TABLE IF NOT EXISTS cli_tokens (
  id text PRIMARY KEY,
  account_id text NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  request_id text NOT NULL REFERENCES cli_device_requests(id) ON DELETE CASCADE,
  label text NOT NULL,
  token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash)=32),
  prefix text NOT NULL,
  auth_version bigint NOT NULL,
  created_at timestamptz NOT NULL,
  expires_at timestamptz NOT NULL,
  last_used_at timestamptz,
  revoked_at timestamptz,
  CHECK (expires_at > created_at)
);
CREATE INDEX IF NOT EXISTS cli_tokens_account_idx ON cli_tokens(account_id,created_at DESC,id);

-- One durable pending card-setup attempt per workspace. A newer CLI request
-- recovers the same attempt instead of creating duplicate Stripe sessions;
-- a completed attempt keeps the saved-card linkage after the CLI request ends.
CREATE TABLE IF NOT EXISTS cli_setup_attempts (
  id text PRIMARY KEY,
  workspace_id text NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  account_id text NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  initiating_request_id text NOT NULL,
  state text NOT NULL CHECK (state IN ('pending','complete','failed')),
  parameters text NOT NULL DEFAULT '',
  stripe_session_id text NOT NULL DEFAULT '',
  checkout_url text NOT NULL DEFAULT '',
  payment_method_id text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS cli_setup_attempts_pending_idx ON cli_setup_attempts(workspace_id) WHERE state='pending';
CREATE INDEX IF NOT EXISTS cli_setup_attempts_workspace_idx ON cli_setup_attempts(workspace_id,created_at DESC,id);
