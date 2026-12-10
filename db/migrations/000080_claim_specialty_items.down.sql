DROP TABLE IF EXISTS claim.claim_line_specialty;
DROP FUNCTION IF EXISTS claim.guard_claim_line_specialty();
DO $migration$
DECLARE tenant uuid;
    previous_tenant text := current_setting('app.tenant_id', true);
BEGIN
    FOR tenant IN SELECT id FROM platform.tenant LOOP
        PERFORM set_config('app.tenant_id', tenant::text, true);
        DELETE FROM iam.role_permission rp USING iam.role r
        WHERE rp.tenant_id=tenant AND rp.role_id=r.id AND r.tenant_id=tenant
          AND r.code='PROVIDER_STAFF' AND r.is_system_role AND rp.permission_code='provider.read';
    END LOOP;
    PERFORM set_config('app.tenant_id', coalesce(previous_tenant, ''), true);
END
$migration$;
