import { createHash, randomUUID } from 'node:crypto';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, request as apiRequest, test } from '@playwright/test';
import type { components } from '../../web/packages/api-client/src/generated/kapsora-v1';
import {
  HostedActor,
  origin,
  readCohort,
  recordEvidence,
  signIn,
} from './hosted-acceptance-support';

type S<K extends keyof components['schemas']> = components['schemas'][K];
test.use({ trace: 'off', screenshot: 'off', video: 'off' });
test.skip(
  process.env['KAPSORA_HOSTED_WRITE'] !== '1' ||
    !process.env['KAPSORA_CHECK_DEMO_PASSWORD'] ||
    !process.env['KAPSORA_HOSTED_COHORT'],
  'requires explicit hosted synthetic-write opt-in and new cohort',
);

test('hosted scanner quarantines an unlinked harmless antivirus test file', async ({ browser }) => {
  test.setTimeout(120_000);
  const cohort = readCohort();
  const page = await browser.newPage({ locale: 'tr-TR', timezoneId: 'Europe/Istanbul' });
  const provider = new HostedActor(await apiRequest.newContext(), 'provider');
  const ids: Record<string, string> = { runId: cohort.runId };
  const priorPath = join(
    process.env['KAPSORA_ACCEPTANCE_OUTPUT']!,
    'hosted-infected-document-acceptance.json',
  );
  if (existsSync(priorPath)) {
    const prior = JSON.parse(readFileSync(priorPath, 'utf8')) as { ids: Record<string, string> };
    if (prior.ids['runId'] === cohort.runId) Object.assign(ids, prior.ids);
  }
  let stage = 'reservation';
  const receipt = () => recordEvidence('hosted-infected-document-acceptance', { ids, stage });
  try {
    await provider.login('provider.a');
    await signIn(page, 'provider.a', 'provider');
    // Standard harmless EICAR scanner test text is built only in memory.
    const signature = [
      'X5O!P%@AP[4\\PZX54(P^)7CC)7}',
      '$EICAR-STANDARD-ANTIVIRUS-',
      'TEST-FILE!$H+H*',
    ].join('');
    expect(signature.length).toBe(68);
    const bytes = Buffer.from(signature);
    const sha256 = createHash('sha256').update(bytes).digest('hex');
    if (ids['documentId']) {
      const previous = (
        await provider.call<S<'Document'>>('GET', `/api/v1/documents/${ids['documentId']}`)
      ).data;
      if (previous.scanStatus === 'CLEAN') {
        ids['pdfControlDocumentId'] = previous.id;
        delete ids['documentId'];
      }
    }
    const reserved = ids['documentId']
      ? undefined
      : await provider.call<S<'DocumentUpload'>>(
          'POST',
          '/api/v1/documents',
          {
            originalFilename: `accept-av-${cohort.runId}-${randomUUID().slice(0, 8)}.txt`,
            contentType: 'text/plain',
            byteSize: bytes.length,
            classification: 'INTERNAL',
          },
          { expected: 201 },
        );
    const documentId = ids['documentId'] || reserved!.data.document.id;
    ids['documentId'] = documentId;
    await receipt();
    if (reserved) expect(reserved.data.upload).toBeTruthy();
    const uploadUrl = new URL(
      reserved?.data.upload?.url ?? `/api/v1/documents/${documentId}/bytes`,
      origin,
    );
    expect(uploadUrl.origin).toBe(origin);
    stage = 'upload';
    await receipt();
    const uploaded = await page.evaluate(
      async ({ path, tenantId, encoded }) => {
        const sessionResponse = await fetch('/api/v1/session', {
          headers: { 'X-Kapsora-App': 'provider' },
        });
        if (sessionResponse.status !== 200)
          return { status: sessionResponse.status, phase: 'session' };
        let session = (await sessionResponse.json()) as {
          csrfToken: string;
          activeTenantId?: string;
        };
        if (session.activeTenantId !== tenantId) {
          const switched = await fetch('/api/v1/session/switch-tenant', {
            method: 'POST',
            headers: {
              'Content-Type': 'application/json',
              'X-CSRF-Token': session.csrfToken,
              'X-Tenant-ID': tenantId,
              'X-Kapsora-App': 'provider',
              'Idempotency-Key': crypto.randomUUID(),
            },
            body: JSON.stringify({ tenantId }),
          });
          if (switched.status !== 200) return { status: switched.status, phase: 'tenant switch' };
          await switched.json();
          const refreshed = await fetch('/api/v1/session', {
            headers: { 'X-Kapsora-App': 'provider' },
          });
          if (refreshed.status !== 200)
            return { status: refreshed.status, phase: 'session refresh' };
          session = (await refreshed.json()) as typeof session;
        }
        const data = Uint8Array.from(atob(encoded), (char) => char.charCodeAt(0));
        try {
          const result = await fetch(path, {
            method: 'PUT',
            headers: {
              'Content-Type': 'text/plain',
              'X-Tenant-ID': tenantId,
              'X-Kapsora-App': 'provider',
              'X-CSRF-Token': session.csrfToken,
            },
            body: data,
          });
          const json = result.headers.get('content-type')?.includes('json');
          const problem = json
            ? ((await result.json()) as { code?: string; type?: string })
            : undefined;
          const code = problem?.code ?? problem?.type;
          const mediaType = result.headers.get('content-type')?.split(';')[0] ?? '';
          const server = result.headers.get('server') ?? '';
          const text = json
            ? ''
            : (await result.text()).slice(0, 80).replace(/[^a-zA-Z0-9 .:-]/g, '');
          return {
            status: result.status,
            phase: 'bytes',
            code,
            mediaType,
            server,
            text,
            sessionTenantId: session.activeTenantId,
            requestedTenantId: tenantId,
          };
        } catch {
          return { status: 0, phase: 'browser transport' };
        }
      },
      {
        path: uploadUrl.pathname + uploadUrl.search,
        tenantId: cohort.tenantId,
        encoded: bytes.toString('base64'),
      },
    );
    recordEvidence('hosted-infected-upload-diagnostic', {
      status: uploaded.status,
      phase: uploaded.phase,
      code: uploaded.code,
      mediaType: uploaded.mediaType,
      server: uploaded.server,
      text: uploaded.text,
      sessionTenantId: uploaded.sessionTenantId,
      requestedTenantId: uploaded.requestedTenantId,
    });
    expect(uploaded.status, `browser bytes upload ${uploaded.phase} ${uploaded.code ?? ''}`).toBe(
      204,
    );
    const completed = await provider.call<S<'Document'>>(
      'POST',
      `/api/v1/documents/${documentId}/complete`,
      { byteSize: bytes.length, sha256 },
    );
    expect(['PENDING', 'SCANNING', 'INFECTED']).toContain(completed.data.scanStatus);
    stage = 'scanner result';
    await receipt();
    await expect
      .poll(
        async () =>
          (await provider.call<S<'Document'>>('GET', `/api/v1/documents/${documentId}`)).data
            .scanStatus,
        { timeout: 60_000 },
      )
      .toBe('INFECTED');
    const infected = (await provider.call<S<'Document'>>('GET', `/api/v1/documents/${documentId}`))
      .data;
    expect(infected.bucket).toBe('quarantine');
    expect(infected.links).toEqual([]);
    expect(infected.sha256).toBe(sha256);
    const refused = await provider.call<{ code: string }>(
      'POST',
      `/api/v1/documents/${documentId}/download`,
      {},
      { expected: 409 },
    );
    expect(refused.data.code).toBe('DOCUMENT_INFECTED');
    stage = 'infected and download denied';
    await receipt();
  } finally {
    await receipt();
    await Promise.allSettled([provider.close(), page.close()]);
  }
});
