import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';

import { createMockServer } from './node';

const { api, server } = createMockServer();
const base = 'http://mock.test/api/v1';
const digest = 'd'.repeat(64);

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => api.reset());
afterAll(() => server.close());

function member() {
  const session = api.signIn('member.a', 'member')!;
  const tenantId = session.activeTenantId!;
  const personId = api.world.reimbursements[0]!.personId;
  const headers = {
    'X-Tenant-ID': tenantId,
    'X-CSRF-Token': session.csrfToken,
    'Idempotency-Key': 'member-document-test',
    'Content-Type': 'application/json',
  };
  return { session, tenantId, personId, headers };
}

async function call(path: string, method: string, headers: Record<string, string>, body?: unknown) {
  const response = await fetch(`${base}${path}`, {
    method,
    headers,
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  return {
    status: response.status,
    body: (await response.json().catch(() => null)) as {
      id?: string;
      code?: string;
      items?: { id: string }[];
      document?: { id: string };
      upload?: { method: string } | null;
      links?: { id: string }[];
    } | null,
  };
}

function source() {
  return api.world.documents.find((d) => d.id === api.world.reimbursements[0]!.receiptDocumentId)!;
}

function clone(over: Partial<ReturnType<typeof source>> = {}) {
  const row = {
    ...source(),
    id: api.world.nextId(),
    sha256: digest,
    duplicateOfDocumentId: null,
    ...over,
  };
  api.world.documents.push(row);
  return row;
}

function ownRequest(personId: string) {
  return api.world.serviceRequests.find(
    (r) => r.requestType === 'REIMBURSEMENT' && r.personId === personId,
  )!;
}

describe('ordinary member document ownership', () => {
  it('filters legacy and foreign rows before paging and refuses their object routes', async () => {
    const { tenantId, personId, headers } = member();
    const own = clone({ ownerPersonId: personId, createdAt: '2026-10-16T12:00:00.000Z' });
    const foreign = clone({
      ownerPersonId: api.world.nextId(),
      createdAt: '2026-10-16T13:00:00.000Z',
    });
    const legacy = clone({ ownerPersonId: null, createdAt: '2026-10-16T14:00:00.000Z' });
    const first = await call('/documents?limit=1', 'GET', headers);
    expect(first.status).toBe(200);
    expect(first.body?.items?.[0]?.id).toBe(own.id);
    expect(first.body?.items?.some((d) => d.id === foreign.id || d.id === legacy.id)).toBe(false);
    for (const row of [foreign, legacy]) {
      expect((await call(`/documents/${row.id}`, 'GET', headers)).status).toBe(404);
      expect(
        (
          await call(`/documents/${row.id}/complete`, 'POST', headers, {
            sha256: digest,
            byteSize: 1,
          })
        ).status,
      ).toBe(404);
      expect((await call(`/documents/${row.id}/download`, 'POST', headers, {})).status).toBe(404);
      expect(
        (
          await call(`/documents/${row.id}/links`, 'POST', headers, {
            aggregateType: 'SERVICE_REQUEST',
            aggregateId: ownRequest(personId).id,
            documentTypeCode: 'RECEIPT',
          })
        ).status,
      ).toBe(404);
      expect(
        (await call(`/documents/${row.id}/links/${api.world.nextId()}`, 'DELETE', headers)).status,
      ).toBe(404);
    }
    expect(
      api.world.documents.filter((d) => d.tenantId === tenantId && d.id === foreign.id),
    ).toHaveLength(1);
  });

  it('reserves a bound linkless upload, and treats another person’s digest as a miss', async () => {
    const { personId, headers } = member();
    const foreign = clone({ ownerPersonId: api.world.nextId(), sha256: digest });
    const created = await call('/documents', 'POST', headers, {
      originalFilename: 'new.pdf',
      contentType: 'application/pdf',
      byteSize: 20,
      classification: 'PERSONAL',
      sha256: digest,
    });
    expect(created.status).toBe(201);
    expect(created.body?.document?.id).not.toBe(foreign.id);
    expect(created.body?.upload?.method).toBe('PUT');
    const row = api.world.documents.find((d) => d.id === created.body?.document?.id)!;
    expect(row.ownerPersonId).toBe(personId);
    expect(row.ownerOrganizationId).toBeNull();
    expect(created.body?.document).not.toHaveProperty('ownerPersonId');
    expect((await call(`/documents/${row.id}`, 'GET', headers)).status).toBe(200);
    expect(
      (
        await call(`/documents/${row.id}/complete`, 'POST', headers, {
          sha256: digest,
          byteSize: 20,
        })
      ).status,
    ).toBe(200);
    expect(row.scanStatus).toBe('SCANNING');
    expect(
      (
        await call('/documents', 'POST', headers, {
          originalFilename: 'bad.pdf',
          contentType: 'application/pdf',
          byteSize: 20,
          ownerOrganizationId: [...api.world.organizations.keys()][0]!,
        })
      ).status,
    ).toBe(422);
  });

  it('projects only own RECEIPT links, but a hidden restriction still blocks download', async () => {
    const { personId, headers } = member();
    const doc = clone({ ownerPersonId: personId, duplicateOfDocumentId: api.world.nextId() });
    const request = ownRequest(personId);
    const link = await call(`/documents/${doc.id}/links`, 'POST', headers, {
      aggregateType: 'SERVICE_REQUEST',
      aggregateId: request.id,
      documentTypeCode: 'RECEIPT',
    });
    expect(link.status).toBe(201);
    const hidden = {
      ...api.world.documentLinks[0]!,
      id: api.world.nextId(),
      documentId: doc.id,
      aggregateType: 'SERVICE_REQUEST' as const,
      aggregateId: api.world.nextId(),
      documentTypeCode: 'MEDICAL_REPORT',
      requiredPermission: 'health.clinical.read',
    };
    api.world.documentLinks.push(hidden);
    const view = await call(`/documents/${doc.id}`, 'GET', headers);
    expect(view.body?.links?.map((l) => l.id)).toEqual([link.body?.id]);
    expect(view.body).not.toHaveProperty('duplicateOfDocumentId');
    expect((await call(`/documents/${doc.id}/download`, 'POST', headers, {})).status).toBe(403);
    expect(
      (
        await call(
          `/documents?aggregateType=SERVICE_REQUEST&aggregateId=${hidden.aggregateId}`,
          'GET',
          headers,
        )
      ).body?.items,
    ).toEqual([]);
    expect((await call(`/documents/${doc.id}/links/${hidden.id}`, 'DELETE', headers)).status).toBe(
      404,
    );
    expect(
      (await call(`/documents/${doc.id}/links/${link.body?.id}`, 'DELETE', headers)).status,
    ).toBe(204);
  });

  it('reuses an owned clean logical duplicate without exposing its canonical ID', async () => {
    const { personId, headers } = member();
    const canonical = clone({ ownerPersonId: api.world.nextId(), sha256: 'f'.repeat(64) });
    const own = clone({
      ownerPersonId: personId,
      sha256: canonical.sha256,
      duplicateOfDocumentId: canonical.id,
    });
    const result = await call('/documents', 'POST', headers, {
      originalFilename: 'again.pdf',
      contentType: 'application/pdf',
      byteSize: 20,
      sha256: canonical.sha256,
    });
    expect(result.status).toBe(201);
    expect(result.body?.document?.id).toBe(own.id);
    expect(result.body?.upload).toBeNull();
    expect(result.body?.document).not.toHaveProperty('duplicateOfDocumentId');
  });

  it('limits member links to an own request receipt with no extra permission', async () => {
    const { personId, headers } = member();
    const doc = clone({ ownerPersonId: personId });
    const own = ownRequest(personId);
    const other = api.world.serviceRequests.find(
      (r) => r.tenantId === own.tenantId && r.personId !== personId,
    )!;
    for (const body of [
      { aggregateType: 'SERVICE_REQUEST', aggregateId: other.id, documentTypeCode: 'RECEIPT' },
      { aggregateType: 'SERVICE_REQUEST', aggregateId: own.id, documentTypeCode: 'INVOICE' },
      { aggregateType: 'BOOKING', aggregateId: own.id, documentTypeCode: 'RECEIPT' },
      {
        aggregateType: 'SERVICE_REQUEST',
        aggregateId: own.id,
        documentTypeCode: 'RECEIPT',
        requiredPermission: 'health.clinical.read',
      },
    ]) {
      expect((await call(`/documents/${doc.id}/links`, 'POST', headers, body)).status).not.toBe(
        201,
      );
    }
    expect(api.world.documentLinks.some((l) => l.documentId === doc.id)).toBe(false);
  });

  it('checks the receipt’s stored person when creating a new reimbursement without requiring a link', async () => {
    const { session, personId, headers } = member();
    const original = ownRequest(personId);
    const request = { ...original, id: api.world.nextId() };
    api.world.serviceRequests.push(request);
    const own = clone({ ownerPersonId: personId, sha256: 'e'.repeat(64) });
    const body = {
      serviceRequestId: request.id,
      receiptDocumentId: own.id,
      requestedAmount: '19.37',
      bankAccount: 'TR330006100519786457841326',
    };
    const before = api.world.reimbursements.length;
    for (const ownerPersonId of [null, api.world.nextId()]) {
      own.ownerPersonId = ownerPersonId;
      const refused = await call('/reimbursements', 'POST', headers, body);
      expect(refused.status).toBe(422);
      expect(refused.body?.code).toBe('REIMBURSEMENT_RECEIPT_UNUSABLE');
      expect(api.world.reimbursements).toHaveLength(before);
    }
    // The reimbursement command also accepts an app-unspecified session with a resolved
    // PERSON binding. That path must not bypass the receipt owner check.
    session.app = null;
    own.ownerPersonId = api.world.nextId();
    expect((await call('/reimbursements', 'POST', headers, body)).status).toBe(422);
    expect(api.world.reimbursements).toHaveLength(before);
    own.ownerPersonId = personId;
    expect((await call('/reimbursements', 'POST', headers, body)).status).toBe(201);
    expect(api.world.reimbursements).toHaveLength(before + 1);
  });
});
