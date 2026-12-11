import { randomUUID } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { expect, request as apiRequest, test } from '@playwright/test';
import { Actor } from './real-api-actor';

const base = process.env['E2E_EXISTING_UI_URL'] ?? '';
test.skip(process.env['E2E_HOSTED_RULE_SUPPLEMENT'] !== '1' || base !== 'https://bioindex.net');

test('owned document rule requires author and separate approver', async () => {
  test.setTimeout(120_000);
  const manifest = JSON.parse(readFileSync('tmp/hosted-role-acceptance/manifest.json', 'utf8')) as {
    runId: string;
    actors: { roleCode: string; username: string; actorId: string }[];
  };
  const actor = (role: string) => manifest.actors.find((a) => a.roleCode === role)!;
  const authorAccount = actor('RULE_AUTHOR');
  const approverAccount = actor('RULE_APPROVER');
  expect(authorAccount.actorId).not.toBe(approverAccount.actorId);
  const author = new Actor(await apiRequest.newContext(), 'backoffice', true);
  const approver = new Actor(await apiRequest.newContext(), 'backoffice', true);
  const consumer = new Actor(await apiRequest.newContext(), 'provider', true);
  const suffix = randomUUID().slice(0, 8).toUpperCase();
  const receipt: Record<string, unknown> = {
    runId: manifest.runId,
    code: `ACCEPT_DOC_${suffix}`,
    phase: 'START',
  };
  const evidence = () => {
    mkdirSync('tmp/hosted-rule-supplement', { recursive: true });
    writeFileSync('tmp/hosted-rule-supplement/receipt.json', JSON.stringify(receipt, null, 2));
  };
  try {
    await author.login(authorAccount.username);
    await approver.login(approverAccount.username);
    await consumer.login(actor('PROVIDER_STAFF').username);
    const set = await author.call<{ id: string; code: string }>(
      'POST',
      '/api/v1/rule-sets',
      {
        code: receipt.code,
        name: `Acceptance document ${suffix}`,
        domainCode: 'HEALTH',
        purpose: 'DOCUMENT',
      },
      { expected: 201 },
    );
    receipt.setId = set.data.id;
    receipt.phase = 'SET_CREATED';
    evidence();
    const version = await author.call<{ id: string }>(
      'POST',
      `/api/v1/rule-sets/${set.data.id}/versions`,
      {
        validFrom: new Date().toISOString().slice(0, 10),
        inputSchema: { claim: 'map' },
      },
      { expected: 201 },
    );
    const id = version.data.id;
    receipt.versionId = id;
    receipt.phase = 'DRAFT';
    evidence();
    await consumer.call('GET', `/api/v1/rule-set-versions/${id}`, undefined, { expected: 403 });
    let saved = await author.call(
      'PUT',
      `/api/v1/rule-set-versions/${id}/rules`,
      {
        items: [
          {
            code: `INV_${suffix}`,
            name: 'Synthetic invoice rule',
            priority: 10,
            condition: 'claim.amount > 100.0',
            explanationCode: 'DOCUMENT_REQUIRED',
            actions: [{ type: 'REQUIRE_DOCUMENT', payload: { documentTypeCode: 'INVOICE' } }],
          },
        ],
      },
      { etag: version.etag },
    );
    saved = await author.call(
      'PUT',
      `/api/v1/rule-set-versions/${id}/test-cases`,
      {
        items: [
          {
            code: `OVER_${suffix}`,
            input: { claim: { amount: 150 } },
            expectedOutcome: 'REVIEW_REQUIRED',
            expectedExplanations: ['DOCUMENT_REQUIRED'],
          },
        ],
      },
      { etag: saved.etag },
    );
    const submitted = await author.call<{ status: string }>(
      'POST',
      `/api/v1/rule-set-versions/${id}/submit`,
      {},
      { etag: saved.etag },
    );
    expect(submitted.data.status).toBe('UNDER_REVIEW');
    await author.call(
      'POST',
      `/api/v1/rule-set-versions/${id}/publish`,
      {},
      { etag: submitted.etag, expected: 403 },
    );
    await approver.call('POST', '/api/v1/session/step-up', {
      password: process.env['KAPSORA_SEED_DEMO_PASSWORD'],
    });
    const published = await approver.call<{ status: string; contentHash: string }>(
      'POST',
      `/api/v1/rule-set-versions/${id}/publish`,
      {},
      { etag: submitted.etag },
    );
    expect(published.data.status).toBe('PUBLISHED');
    expect(published.data.contentHash).toMatch(/^[0-9a-f]{64}$/);
    receipt.contentHash = published.data.contentHash;
    receipt.phase = 'PUBLISHED';
    evidence();
  } finally {
    await Promise.allSettled([author.close(), approver.close(), consumer.close()]);
  }
});
