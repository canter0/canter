ALTER TABLE sandbox_jobs ADD COLUMN workflow_negotiated boolean NOT NULL DEFAULT false;
ALTER TABLE sandboxes ADD COLUMN workflow_generation integer;
