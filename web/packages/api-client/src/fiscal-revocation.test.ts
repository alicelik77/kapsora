import { expect, it, vi } from 'vitest';
import { createKapsoraClient } from './client';
import { fiscalOperations } from './fiscal';

it('sends current CRL evidence requests with tenant, version, idempotency and exact body', async () => {
  const requests: Request[] = [];
  const evidence = { id: 'evidence-1', signatureEvidenceId: 'signature-1', outcome: 'GOOD' };
  const fakeFetch = vi.fn(async (request: Request) => {
    requests.push(request);
    const payload =
      request.method === 'POST'
        ? { evidence, reused: false }
        : { evidence: [evidence], nextCursor: 'evidence-1' };
    return new Response(JSON.stringify(payload), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    });
  }) as unknown as typeof fetch;
  const ops = fiscalOperations(
    createKapsoraClient({
      baseUrl: 'http://test.invalid',
      fetch: fakeFetch,
      csrfToken: () => 'csrf-token',
      app: 'backoffice',
    }),
  );
  const list = await ops.getRevocationVerification('tenant-1', 'inbox-1', 'cursor-1');
  expect(list.evidence).toHaveLength(1);
  expect(new URL(requests[0]!.url).searchParams.get('cursor')).toBe('cursor-1');
  expect(requests[0]!.headers.get('X-Tenant-ID')).toBe('tenant-1');
  await ops.checkRevocationVerification(
    'tenant-1',
    'inbox-1',
    '"7"',
    'key-1',
    'signature-1',
    'AQID',
  );
  expect(requests[1]!.headers.get('If-Match')).toBe('"7"');
  expect(requests[1]!.headers.get('Idempotency-Key')).toBe('key-1');
  expect(requests[1]!.headers.get('X-CSRF-Token')).toBe('csrf-token');
  expect(requests[1]!.headers.get('X-Kapsora-App')).toBe('backoffice');
  expect(await requests[1]!.json()).toEqual({
    signatureEvidenceId: 'signature-1',
    crlDerBase64: 'AQID',
  });
});

it('downloads v2 fixtures as bytes without submitting them', async () => {
  const requests: Request[] = [];
  const fakeFetch = vi.fn(async (request: Request) => {
    requests.push(request);
    return new Response(new Uint8Array([1, 2, 3]), { status: 200 });
  }) as unknown as typeof fetch;
  const ops = fiscalOperations(
    createKapsoraClient({ baseUrl: 'http://test.invalid', fetch: fakeFetch }),
  );
  expect(new Uint8Array(await ops.signedFixtureV2('tenant-1'))).toEqual(new Uint8Array([1, 2, 3]));
  expect(new Uint8Array(await ops.goodCRLFixture('tenant-1'))).toEqual(new Uint8Array([1, 2, 3]));
  expect(new Uint8Array(await ops.revokedCRLFixture('tenant-1'))).toEqual(
    new Uint8Array([1, 2, 3]),
  );
  expect(requests.map((request) => request.method)).toEqual(['GET', 'GET', 'GET']);
  expect(requests.map((request) => new URL(request.url).pathname)).toEqual([
    '/api/v1/fiscal/signature-fixtures/signed-invoice-v2',
    '/api/v1/fiscal/signature-fixtures/good-crl-v2',
    '/api/v1/fiscal/signature-fixtures/revoked-crl-v2',
  ]);
});
