-- The mode is a property of a database, not of one process. There is deliberately no
-- default row: startup binds the mode and (when encrypted) an encrypted verifier.
CREATE TABLE platform.field_crypto_state (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    mode text NOT NULL CHECK (mode IN ('encrypted', 'plaintext')),
    key_verifier bytea,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((mode = 'encrypted' AND key_verifier IS NOT NULL)
        OR (mode = 'plaintext' AND key_verifier IS NULL))
);

DO $$ BEGIN
    IF current_setting('kapsora.skip_legacy_grants', true) IS DISTINCT FROM 'on'
       AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kapsora_app') THEN
        GRANT SELECT, INSERT ON platform.field_crypto_state TO kapsora_app;
    END IF;
END $$;
