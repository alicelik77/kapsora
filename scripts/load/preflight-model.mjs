import { createHash } from 'node:crypto';

export function fixtureDigest(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

export function validateResources(resources) {
  if (
    !resources ||
    !Number.isInteger(resources.cpuCores) ||
    resources.cpuCores < 1 ||
    !Number.isInteger(resources.memoryMiB) ||
    resources.memoryMiB < 512 ||
    !Number.isInteger(resources.storageGiB) ||
    resources.storageGiB < 1 ||
    !['operator-host-inventory', 'cloud-instance-inventory'].includes(resources.source) ||
    !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d/.test(resources.observedAt ?? '')
  ) {
    throw new Error('Supply measured target CPU, memory, storage, source and observation time.');
  }
  return resources;
}

export function classifyCapacity(counts, fixture, resources) {
  validateResources(resources);
  const cases = fixture.cases;
  const accountKeys = new Set(
    Object.values(cases)
      .flat()
      .map((item) => `${item.app}:${item.tenantId}:${item.username}`),
  );
  const measured = {
    activePersons: counts.activePersons,
    historicalCoreRecords: counts.historicalCoreRecords,
    memberSessions: counts.memberSessions,
    staffSessions: counts.staffSessions,
    distinctFixtureAccounts: accountKeys.size,
  };
  for (const [key, value] of Object.entries(measured)) {
    if (!Number.isSafeInteger(value) || value < 0) throw new Error(`Invalid ${key} count.`);
  }
  return {
    measured,
    capacityReady:
      measured.activePersons >= 1_000_000 &&
      measured.historicalCoreRecords >= 10_000_000 &&
      measured.memberSessions >= 5_000 &&
      measured.staffSessions >= 200 &&
      measured.distinctFixtureAccounts >= 5_200,
  };
}

export function validatePreflight(receipt, fixture, digest, { small = false } = {}) {
  if (
    receipt?.schemaVersion !== 1 ||
    receipt.environment !== fixture.environment.name ||
    receipt.fixtureSha256 !== digest ||
    receipt.databaseObserved !== true ||
    receipt.resourceObserved !== true
  ) {
    throw new Error('Run a fresh dedicated-target preflight for this exact fixture.');
  }
  const capacity = classifyCapacity(receipt.counts, fixture, receipt.resources);
  if (!small && !capacity.capacityReady) {
    throw new Error('Target dataset/session/account capacity is below the full load gate.');
  }
  return capacity;
}
