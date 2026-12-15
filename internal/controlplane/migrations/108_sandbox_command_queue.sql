-- A paused chat already has its command in the durable operator checkpoint.
-- No tool side effect has been issued at this boundary.
ALTER TABLE operator_runs ADD COLUMN IF NOT EXISTS sandbox_wait_id text;
ALTER TABLE operator_runs ADD COLUMN IF NOT EXISTS sandbox_wait_generation integer;
ALTER TABLE operator_runs ADD COLUMN IF NOT EXISTS sandbox_wait_call text;
ALTER TABLE operator_runs ADD COLUMN IF NOT EXISTS sandbox_wait_until timestamptz;

-- Requests outside hosted chat have no checkpoint. Keep only sealed inputs
-- while waiting. Hand off the same job ID to sandbox_jobs on dispatch.
CREATE TABLE IF NOT EXISTS sandbox_command_queue (
    job_id text PRIMARY KEY,
    sandbox_id text NOT NULL REFERENCES sandboxes(id) ON DELETE CASCADE,
    generation integer NOT NULL,
    actor_kind text NOT NULL,
    actor_id text NOT NULL,
    session_id text NOT NULL,
    api_key_id text NOT NULL,
    workflow boolean NOT NULL,
    key_id text NOT NULL,
    payload bytea,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    state text NOT NULL DEFAULT 'queued' CHECK(state IN ('queued','dispatching','cancelled','failed','unknown')),
    failure text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS sandbox_command_waiting ON sandbox_command_queue(sandbox_id,created_at,job_id) WHERE state IN ('queued','dispatching');
CREATE INDEX IF NOT EXISTS sandbox_command_retention ON sandbox_command_queue(updated_at);
