import { HttpResponse, http, type HttpHandler } from 'msw';
import type { MockWorld } from './data';
import {
  ANY,
  etagOf,
  guardTenant,
  parseIfMatch,
  pathParam,
  problem,
  readJson,
  requireIdempotencyKey,
  wait,
  type MockApi,
  type Schemas,
} from './handlers';

interface ConfigState {
  admission: Map<string, { value: Schemas['ProgramAdmissionService']; version: number }>;
  templates: Map<string, Schemas['ProvisionTemplatePolicy'][]>;
}
const states = new WeakMap<MockWorld, ConfigState>();
function state(world: MockWorld): ConfigState {
  let found = states.get(world);
  if (!found) {
    found = { admission: new Map(), templates: new Map() };
    states.set(world, found);
  }
  return found;
}

export function programClinicalConfigHandlers(api: MockApi): HttpHandler[] {
  const guard = (request: Request, mutation: boolean) => {
    const program = guardTenant(api, request, 'program.manage', mutation);
    if ('error' in program) return program;
    const settings = guardTenant(api, request, 'platform.tenant_settings.manage', mutation);
    return 'error' in settings ? settings : program;
  };
  const owned = (tenantId: string, programId: string) =>
    api.world.programs.some((row) => row.id === programId && row.tenantId === tenantId);
  return [
    http.get(
      `${ANY}/api/v1/admin/programs/:programId/admission-service`,
      async ({ request, params }) => {
        await wait(api);
        const g = guard(request, false);
        if ('error' in g) return g.error;
        const programId = pathParam(params, 'programId');
        if (!owned(g.tenantId, programId))
          return problem(api, 404, 'PROGRAM_NOT_FOUND', 'Program bulunamadı');
        const saved = state(api.world).admission.get(programId);
        const defaultServiceCode =
          api.world.serviceDefinitions.find(
            (row) => row.tenantId === g.tenantId && row.active && row.defaultUnitType === 'NIGHT',
          )?.code ?? '';
        const value = saved?.value ?? {
          programId,
          configured: false,
          defaultServiceCode,
          serviceCode: defaultServiceCode,
          requireReportAdmissionDate: false,
        };
        return HttpResponse.json(value, { headers: { ETag: etagOf(saved?.version ?? 1) } });
      },
    ),
    http.put(
      `${ANY}/api/v1/admin/programs/:programId/admission-service`,
      async ({ request, params }) => {
        await wait(api);
        const g = guard(request, true);
        if ('error' in g) return g.error;
        const missing = requireIdempotencyKey(api, request);
        if (missing) return missing;
        const programId = pathParam(params, 'programId');
        if (!owned(g.tenantId, programId))
          return problem(api, 404, 'PROGRAM_NOT_FOUND', 'Program bulunamadı');
        const configs = state(api.world).admission;
        const current = configs.get(programId);
        if (parseIfMatch(request.headers.get('If-Match')) !== (current?.version ?? 1))
          return problem(api, 412, 'ETAG_MISMATCH', 'Ayar değişti');
        const body = await readJson<Schemas['SetProgramAdmissionServiceRequest']>(request);
        const service = api.world.serviceDefinitions.find(
          (row) =>
            row.tenantId === g.tenantId &&
            row.active &&
            row.code === body?.serviceCode &&
            row.defaultUnitType === 'NIGHT',
        );
        if (!service || typeof body?.requireReportAdmissionDate !== 'boolean')
          return problem(api, 422, 'ADMISSION_SERVICE_INVALID', 'Yatış hizmeti geçersiz');
        const version = (current?.version ?? 1) + 1;
        const value = {
          programId,
          configured: true,
          defaultServiceCode: current?.value.defaultServiceCode ?? service.code,
          serviceCode: service.code,
          requireReportAdmissionDate: body.requireReportAdmissionDate,
        };
        configs.set(programId, { value, version });
        return HttpResponse.json(value, { headers: { ETag: etagOf(version) } });
      },
    ),
    http.get(
      `${ANY}/api/v1/programs/:programId/provision-templates`,
      async ({ request, params }) => {
        await wait(api);
        const g = guard(request, false);
        if ('error' in g) return g.error;
        const programId = pathParam(params, 'programId');
        if (!owned(g.tenantId, programId))
          return problem(api, 404, 'PROGRAM_NOT_FOUND', 'Program bulunamadı');
        return HttpResponse.json({ items: state(api.world).templates.get(programId) ?? [] });
      },
    ),
    http.post(
      `${ANY}/api/v1/programs/:programId/provision-templates`,
      async ({ request, params }) => {
        await wait(api);
        const g = guard(request, true);
        if ('error' in g) return g.error;
        const missing = requireIdempotencyKey(api, request);
        if (missing) return missing;
        const programId = pathParam(params, 'programId');
        if (!owned(g.tenantId, programId))
          return problem(api, 404, 'PROGRAM_NOT_FOUND', 'Program bulunamadı');
        const body = await readJson<Schemas['CreateProvisionTemplatePolicy']>(request);
        if (
          !body ||
          !/^\d{4}-\d{2}-\d{2}$/.test(body.effectiveFrom) ||
          !body.sourceRef.trim() ||
          typeof body.requiresDischarge !== 'boolean'
        )
          return problem(api, 422, 'PROVISION_TEMPLATE_INVALID', 'Şablon alanları geçersiz');
        const templates = state(api.world).templates;
        const rows = templates.get(programId) ?? [];
        const row: Schemas['ProvisionTemplatePolicy'] = {
          id: api.world.nextId(),
          programId,
          version: rows.length + 1,
          rowVersion: 1,
          status: 'DRAFT',
          effectiveFrom: body.effectiveFrom,
          requiresDischarge: body.requiresDischarge,
          sourceRef: body.sourceRef.trim(),
          createdAt: new Date().toISOString(),
          createdBy: g.session.account.actorId,
        };
        templates.set(programId, [...rows, row]);
        return HttpResponse.json(row, { status: 201, headers: { ETag: etagOf(1) } });
      },
    ),
    http.post(
      `${ANY}/api/v1/programs/:programId/provision-templates/:version/activate`,
      async ({ request, params }) => {
        await wait(api);
        const g = guard(request, true);
        if ('error' in g) return g.error;
        const missing = requireIdempotencyKey(api, request);
        if (missing) return missing;
        const programId = pathParam(params, 'programId');
        if (!owned(g.tenantId, programId))
          return problem(api, 404, 'PROGRAM_NOT_FOUND', 'Program bulunamadı');
        const version = Number(pathParam(params, 'version'));
        const row = state(api.world)
          .templates.get(programId)
          ?.find((item) => item.version === version);
        if (!row) return problem(api, 404, 'PROVISION_TEMPLATE_NOT_FOUND', 'Şablon bulunamadı');
        if (parseIfMatch(request.headers.get('If-Match')) !== row.rowVersion)
          return problem(api, 412, 'ETAG_MISMATCH', 'Şablon değişti');
        if (row.status !== 'DRAFT' || row.createdBy === g.session.account.actorId)
          return problem(
            api,
            409,
            'PROVISION_TEMPLATE_ACTIVATION_DENIED',
            'Taslağı farklı bir yetkili etkinleştirmeli',
          );
        row.status = 'ACTIVE';
        row.activatedAt = new Date().toISOString();
        row.activatedBy = g.session.account.actorId;
        row.rowVersion += 1;
        return HttpResponse.json(row, { headers: { ETag: etagOf(row.rowVersion) } });
      },
    ),
  ];
}
