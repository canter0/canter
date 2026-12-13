-- Operator-only grants waive the monthly awake-time limit, not idle sleep,
-- sandbox counts or billing for paid sizes. Deleting the row revokes a grant.
CREATE TABLE sandbox_unlimited_hours (
    workspace_id text PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    granted_at timestamptz NOT NULL DEFAULT now()
);
