-- Empty on normal installations. Explicit panel-demo startup alone provisions
-- the extension; durable history must survive later permission/grant removal.
CREATE FUNCTION platform.guard_panel_demo_actor_pin() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN
  RAISE EXCEPTION 'panel demo actor ownership is immutable' USING ERRCODE='23000';
 END IF;
 IF NEW.username IS DISTINCT FROM OLD.username OR NEW.actor_id IS DISTINCT FROM OLD.actor_id THEN
  RAISE EXCEPTION 'panel demo actor ownership is immutable' USING ERRCODE='23000';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_panel_demo_actor_pin BEFORE UPDATE OR DELETE ON platform.panel_demo_actor
 FOR EACH ROW EXECUTE FUNCTION platform.guard_panel_demo_actor_pin();

CREATE TABLE platform.panel_demo_extension (
 extension_key text PRIMARY KEY CHECK(length(extension_key) BETWEEN 1 AND 80),
 extension_version integer NOT NULL CHECK(extension_version > 0),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 maker_actor_id uuid NOT NULL,
 checker_actor_id uuid NOT NULL,
 maker_membership_id uuid NOT NULL,
 checker_membership_id uuid NOT NULL,
 maker_role_id uuid NOT NULL,
 checker_role_id uuid NOT NULL,
 maker_grant_id uuid NOT NULL,
 checker_grant_id uuid NOT NULL,
 permission_manifest_sha256 bytea NOT NULL CHECK(octet_length(permission_manifest_sha256)=32),
 applied_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CHECK(maker_actor_id <> checker_actor_id),
 CHECK(maker_role_id <> checker_role_id),
 CHECK(maker_grant_id <> checker_grant_id)
);
SELECT platform.make_append_only('platform.panel_demo_extension'::regclass);
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT ON platform.panel_demo_extension TO kapsora_app;
 END IF;
END $$;
