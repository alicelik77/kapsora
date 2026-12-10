-- A durable ownership marker for the optional panel demo fixture. Initialization is
-- deliberately multi-transactional because ordinary services and object storage write
-- independently. An interrupted INITIALIZING run is safe to resume.
CREATE TABLE platform.panel_demo_installation (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    fixture_version integer NOT NULL CHECK (fixture_version > 0),
    status text NOT NULL CHECK (status IN ('INITIALIZING', 'COMPLETE')),
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    completed_at timestamptz,
    CHECK ((status = 'INITIALIZING' AND completed_at IS NULL)
        OR (status = 'COMPLETE' AND completed_at IS NOT NULL))
);

-- The direct-login whitelist is pinned to fixture actor IDs, so deleting a
-- fixture account and creating a new actor with the same username cannot take
-- over its demo capability.
CREATE TABLE platform.panel_demo_actor (
    username text PRIMARY KEY,
    actor_id uuid NOT NULL UNIQUE REFERENCES iam.actor(id) ON DELETE RESTRICT
);

DO $$ BEGIN
    IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
       AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kapsora_app') THEN
        GRANT SELECT, INSERT, UPDATE ON platform.panel_demo_installation TO kapsora_app;
        GRANT SELECT, INSERT, UPDATE ON platform.panel_demo_actor TO kapsora_app;
    END IF;
END $$;
