import { HttpResponse, http, type HttpHandler } from 'msw';

import type { MockApi } from './handlers';
import {
  ANY,
  etagOf,
  guardTenant,
  organizationScope,
  pathParam,
  problem,
  readJson,
  requireIdempotencyKey,
  requireIfMatch,
  withinScope,
} from './handlers';
import type { components } from '../generated/kapsora-v1';

type NumberRecord = components['schemas']['InvoiceElectronicNumber'];
type Capability = components['schemas']['ProviderEInvoiceCapability'];
const state = new WeakMap<
  MockApi,
  { numbers: Map<string, NumberRecord>; capabilities: Capability[] }
>();
function records(api: MockApi) {
  let found = state.get(api);
  if (!found) {
    found = { numbers: new Map(), capabilities: [] };
    state.set(api, found);
  }
  return found;
}
export function resetElectronicInvoiceMock(api: MockApi) {
  state.delete(api);
}

export function electronicInvoiceHandlers(api: MockApi): HttpHandler[] {
  const invoice = (tenantId: string, id: string) =>
    api.world.invoices.find((row) => row.tenantId === tenantId && row.id === id);
  const provider = (tenantId: string, id: string) =>
    api.world.providers.find(
      (row) => row.tenantId === tenantId && row.id === id && row.status === 'ACTIVE',
    );
  return [
    http.get(`${ANY}/api/v1/invoices/:invoiceId/electronic-number`, ({ request, params }) => {
      const g = guardTenant(api, request, 'invoice.read', false);
      if ('error' in g) return g.error;
      const row = invoice(g.tenantId, pathParam(params, 'invoiceId'));
      if (
        !row ||
        !withinScope(organizationScope(api, g.session, g.tenantId), row.providerOrganizationId)
      )
        return problem(api, 404, 'INVOICE_NOT_FOUND', 'Fatura bulunamadı');
      const value = records(api).numbers.get(row.id);
      return value
        ? HttpResponse.json(value, { headers: { ETag: etagOf(value.rowVersion) } })
        : problem(api, 404, 'ELECTRONIC_NUMBER_MISSING', 'E-fatura numarası kaydedilmedi');
    }),
    http.put(`${ANY}/api/v1/invoices/:invoiceId/electronic-number`, async ({ request, params }) => {
      const g = guardTenant(api, request, 'invoice.manage', true);
      if ('error' in g) return g.error;
      const missing = requireIdempotencyKey(api, request);
      if (missing) return missing;
      const version = requireIfMatch(api, request);
      if (version instanceof Response) return version;
      const row = invoice(g.tenantId, pathParam(params, 'invoiceId'));
      if (
        !row ||
        !withinScope(organizationScope(api, g.session, g.tenantId), row.providerOrganizationId)
      )
        return problem(api, 404, 'INVOICE_NOT_FOUND', 'Fatura bulunamadı');
      if (version !== row.rowVersion)
        return problem(api, 412, 'VERSION_MISMATCH', 'Fatura değişti');
      if (
        !['DRAFT', 'SUBMITTED', 'IN_BATCH', 'RETURNED', 'APPROVED', 'PARTIALLY_APPROVED'].includes(
          row.status,
        )
      )
        return problem(
          api,
          409,
          'ELECTRONIC_NUMBER_LOCKED',
          'Fatura numarası artık değiştirilemez',
        );
      const body = await readJson<{ number?: string }>(request);
      const number = body?.number?.trim() ?? '';
      if (!/^[A-Za-z0-9][A-Za-z0-9._/-]{0,63}$/.test(number))
        return problem(api, 422, 'VALIDATION_FAILED', 'Geçerli e-fatura numarası gerekli');
      if (records(api).numbers.get(row.id)?.number === number)
        return problem(api, 409, 'ELECTRONIC_NUMBER_LOCKED', 'Numara değişmedi');
      if (
        api.world.invoices.some(
          (other) =>
            other.id !== row.id &&
            other.tenantId === g.tenantId &&
            other.providerOrganizationId === row.providerOrganizationId &&
            records(api).numbers.get(other.id)?.number === number,
        )
      )
        return problem(api, 409, 'ELECTRONIC_NUMBER_TAKEN', 'Numara kullanılıyor');
      row.rowVersion += 1;
      const value: NumberRecord = {
        invoiceId: row.id,
        number,
        recordedAt: new Date().toISOString(),
        recordedBy: g.session.account.actorId,
        rowVersion: row.rowVersion,
      };
      records(api).numbers.set(row.id, value);
      return HttpResponse.json(value, { headers: { ETag: etagOf(row.rowVersion) } });
    }),
    http.get(`${ANY}/api/v1/providers/:providerId/einvoice-capabilities`, ({ request, params }) => {
      const g = guardTenant(api, request, 'provider.manage', false);
      if ('error' in g) return g.error;
      const row = provider(g.tenantId, pathParam(params, 'providerId'));
      if (
        !row ||
        !withinScope(organizationScope(api, g.session, g.tenantId), row.tenantOrganizationId)
      )
        return problem(api, 404, 'PROVIDER_NOT_FOUND', 'Sağlayıcı bulunamadı');
      return HttpResponse.json({
        items: records(api)
          .capabilities.filter((item) => item.providerOrganizationId === row.tenantOrganizationId)
          .sort((a, b) => b.version - a.version),
      });
    }),
    http.post(
      `${ANY}/api/v1/providers/:providerId/einvoice-capabilities`,
      async ({ request, params }) => {
        const g = guardTenant(api, request, 'provider.manage', true);
        if ('error' in g) return g.error;
        const missing = requireIdempotencyKey(api, request);
        if (missing) return missing;
        const row = provider(g.tenantId, pathParam(params, 'providerId'));
        if (
          !row ||
          !withinScope(organizationScope(api, g.session, g.tenantId), row.tenantOrganizationId)
        )
          return problem(api, 404, 'PROVIDER_NOT_FOUND', 'Sağlayıcı bulunamadı');
        const body = await readJson<{
          effectiveFrom?: string;
          copyOnSubmit?: boolean;
          sourceRef?: string;
        }>(request);
        if (
          !body ||
          !/^\d{4}-\d{2}-\d{2}$/.test(body.effectiveFrom ?? '') ||
          typeof body.copyOnSubmit !== 'boolean' ||
          !body.sourceRef?.trim() ||
          body.sourceRef.length > 500
        )
          return problem(api, 422, 'VALIDATION_FAILED', 'Etkin tarih ve kaynak gerekli');
        const previous = records(api).capabilities.filter(
          (item) => item.providerOrganizationId === row.tenantOrganizationId,
        );
        const item: Capability = {
          id: api.world.nextId(),
          providerOrganizationId: row.tenantOrganizationId,
          version: Math.max(0, ...previous.map((value) => value.version)) + 1,
          effectiveFrom: body.effectiveFrom!,
          copyOnSubmit: body.copyOnSubmit,
          sourceRef: body.sourceRef.trim(),
          status: 'DRAFT',
          createdAt: new Date().toISOString(),
          createdBy: g.session.account.actorId,
          rowVersion: 1,
        };
        records(api).capabilities.push(item);
        return HttpResponse.json(item, { status: 201, headers: { ETag: etagOf(1) } });
      },
    ),
    http.post(
      `${ANY}/api/v1/providers/:providerId/einvoice-capabilities/:capabilityId/activate`,
      ({ request, params }) => {
        const g = guardTenant(api, request, 'provider.manage', true);
        if ('error' in g) return g.error;
        const missing = requireIdempotencyKey(api, request);
        if (missing) return missing;
        const version = requireIfMatch(api, request);
        if (version instanceof Response) return version;
        const row = provider(g.tenantId, pathParam(params, 'providerId'));
        if (
          !row ||
          !withinScope(organizationScope(api, g.session, g.tenantId), row.tenantOrganizationId)
        )
          return problem(api, 404, 'PROVIDER_NOT_FOUND', 'Sağlayıcı bulunamadı');
        const item = records(api).capabilities.find(
          (value) =>
            value.id === pathParam(params, 'capabilityId') &&
            value.providerOrganizationId === row.tenantOrganizationId,
        );
        if (!item) return problem(api, 404, 'ELECTRONIC_CAPABILITY_NOT_FOUND', 'Profil bulunamadı');
        if (item.status !== 'DRAFT' || item.rowVersion !== version)
          return problem(api, 412, 'ELECTRONIC_CAPABILITY_STALE', 'Profil değişti');
        if (item.createdBy === g.session.account.actorId)
          return problem(api, 403, 'MAKER_CHECKER_REQUIRED', 'Oluşturan onaylayamaz');
        item.status = 'ACTIVE';
        item.rowVersion += 1;
        item.activatedAt = new Date().toISOString();
        item.activatedBy = g.session.account.actorId;
        return HttpResponse.json(item, { headers: { ETag: etagOf(item.rowVersion) } });
      },
    ),
  ];
}
