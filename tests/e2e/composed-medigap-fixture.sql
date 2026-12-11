-- Run only in the disposable browser database after the panel demo is ready.
WITH fixture AS (
    SELECT p.tenant_id, p.id AS program_id, p.sponsor_tenant_organization_id, plan.id AS plan_id,
           provider.id AS provider_id, service.id AS service_id, maker.id AS maker_id,
           checker.id AS checker_id
    FROM benefit.program p
    JOIN platform.tenant tenant ON tenant.id = p.tenant_id AND tenant.code = 'DEMO_A'
    JOIN benefit.plan plan ON plan.program_id = p.id AND plan.code = 'DEMO_STANDARD'
    JOIN directory.tenant_organization provider
         ON provider.tenant_id = p.tenant_id AND provider.tenant_code = 'DEMO_HOSPITAL'
    JOIN catalog.service_definition service
         ON service.tenant_id = p.tenant_id AND service.code = 'PHYSIO_SESSION'
    JOIN iam.actor maker ON maker.identity_issuer = 'kapsora' AND maker.identity_subject = 'admin.a'
    JOIN iam.actor checker ON checker.identity_issuer = 'kapsora' AND checker.identity_subject = 'doctor.a'
    WHERE p.code = 'DEMO_BENEFIT'
), requirement AS (
    INSERT INTO health.medical_report_requirement
        (tenant_id, program_id, service_definition_id, schema_version, required, report_type,
         effective_from, source_ref, status, created_by, activated_at, activated_by)
    SELECT tenant_id, program_id, service_id, 'LOCAL_J_V1', true, 'FIZIK_TEDAVI',
           (now() AT TIME ZONE 'Europe/Istanbul')::date, 'SYNTHETIC_LOCAL_J', 'ACTIVE',
           maker_id, clock_timestamp(), checker_id
    FROM fixture
    RETURNING program_id
)
SELECT json_build_object('tenantId', tenant_id, 'programId', fixture.program_id, 'planId', plan_id,
                         'sponsorOrganizationId', sponsor_tenant_organization_id,
                         'providerOrganizationId', provider_id)
FROM fixture JOIN requirement USING (program_id);
