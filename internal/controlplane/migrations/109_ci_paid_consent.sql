ALTER TABLE ci_settings
    ADD COLUMN paid_customer_id text NOT NULL DEFAULT '',
    ADD COLUMN paid_subscription_id text NOT NULL DEFAULT '';
