ALTER TABLE sandboxes ADD COLUMN IF NOT EXISTS boot_retry_pending boolean NOT NULL DEFAULT false;
