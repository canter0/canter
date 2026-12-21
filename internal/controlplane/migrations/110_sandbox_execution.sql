ALTER TABLE cli_tokens ADD COLUMN sandbox_grant_id text;
CREATE UNIQUE INDEX cli_token_sandbox_grant ON cli_tokens(sandbox_grant_id) WHERE sandbox_grant_id IS NOT NULL;
ALTER TABLE sandboxes ADD COLUMN cli_grant_id text;
ALTER TABLE sandbox_command_queue ADD COLUMN cli_grant_id text NOT NULL DEFAULT '';
CREATE TABLE sandbox_job_requests (
    sandbox_id text NOT NULL REFERENCES sandboxes(id) ON DELETE CASCADE,
    key_hash bytea NOT NULL,
    request_hash bytea NOT NULL,
    generation integer NOT NULL,
    job_id text NOT NULL UNIQUE,
    cli_grant_id text NOT NULL DEFAULT '',
    PRIMARY KEY(sandbox_id, key_hash)
);
