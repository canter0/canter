ALTER TABLE workspace_billing
    ADD COLUMN checkout_intent_id text NOT NULL DEFAULT '',
    ADD COLUMN checkout_started_at timestamptz,
    ADD COLUMN checkout_parameters text NOT NULL DEFAULT '',
    ADD COLUMN checkout_customer_email text NOT NULL DEFAULT '',
    ADD COLUMN checkout_phase text NOT NULL DEFAULT '' CHECK (checkout_phase IN ('', 'pending', 'expired', 'finished'));

UPDATE workspace_billing
SET checkout_intent_id = 'legacy_' || checkout_id,
    checkout_started_at = updated_at,
    checkout_phase = 'pending'
WHERE customer_id IS NOT NULL AND checkout_id <> '' AND checkout_url <> '' AND checkout_plan IN ('payg', 'pro');

CREATE UNIQUE INDEX workspace_billing_checkout_intent
ON workspace_billing(checkout_intent_id) WHERE checkout_intent_id <> '';
