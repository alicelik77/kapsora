import assert from 'node:assert/strict';
import { test } from 'node:test';
import { classifyCapacity, validatePreflight } from '../../scripts/load/preflight-model.mjs';

const resources = {
  cpuCores: 8,
  memoryMiB: 32768,
  storageGiB: 250,
  source: 'operator-host-inventory',
  observedAt: '2026-11-11T10:00:00Z',
};
const fixture = {
  environment: { name: 'dedicated-test', kind: 'dedicated-load' },
  cases: Object.fromEntries(
    ['read', 'write', 'eligibility', 'hold', 'import'].map((name) => [
      name,
      [{ app: 'member', tenantId: 'synthetic', username: `${name}-one` }],
    ]),
  ),
};

test('preflight refuses stale receipts and unsupported resource claims', () => {
  const counts = {
    activePersons: 1_000_000,
    historicalCoreRecords: 10_000_000,
    memberSessions: 5_000,
    staffSessions: 200,
  };
  const receipt = {
    schemaVersion: 1,
    environment: 'dedicated-test',
    fixtureSha256: 'hash',
    databaseObserved: true,
    resourceObserved: true,
    resources,
    counts,
  };
  assert.throws(() => validatePreflight(receipt, fixture, 'changed'), /fresh/);
  assert.throws(
    () => classifyCapacity(counts, fixture, { ...resources, memoryMiB: 'unknown' }),
    /measured/,
  );
  assert.throws(() => validatePreflight(receipt, fixture, 'hash'), /below/);
});

test('counts actual distinct account contexts and keeps a small dataset unqualified', () => {
  const counts = {
    activePersons: 500,
    historicalCoreRecords: 3_000,
    memberSessions: 2,
    staffSessions: 1,
  };
  const result = classifyCapacity(counts, fixture, resources);
  assert.equal(result.measured.distinctFixtureAccounts, 5);
  assert.equal(result.capacityReady, false);
});

test('rejects impossible or unmeasured count fields', () => {
  const counts = {
    activePersons: 1,
    historicalCoreRecords: 1,
    memberSessions: -1,
    staffSessions: 0,
  };
  assert.throws(() => classifyCapacity(counts, fixture, resources), /memberSessions/);
});
