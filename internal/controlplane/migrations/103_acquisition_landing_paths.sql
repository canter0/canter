-- Acquisition landing paths are a fixed allowlist of public pages. No URLs,
-- IPs or query strings are stored.
ALTER TABLE acquisition_visits DROP CONSTRAINT IF EXISTS acquisition_visits_landing_path_check;
ALTER TABLE acquisition_visits ADD CONSTRAINT acquisition_visits_landing_path_check
    CHECK (landing_path IN ('/','/pricing','/pricing/infra','/docs',
        '/sandboxes/computers','/sandboxes/cost','/sandboxes/super','/sandboxes/saved-environments',
        '/vps','/vps/apps','/ci','/ci/workspace',
        '/compare/e2b','/compare/daytona','/compare/github-actions-runners'));
