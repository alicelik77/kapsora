/** A bounded, disposable-only diagnostic. It is not a capacity acceptance metric. */
export function validateObservationTarget(raw, expectedName) {
  let url;
  try {
    url = new URL(raw);
  } catch {
    throw new Error('A disposable PostgreSQL target URL is required.');
  }
  const name = decodeURIComponent(url.pathname.slice(1));
  if (
    !['postgres:', 'postgresql:'].includes(url.protocol) ||
    url.hostname !== '127.0.0.1' ||
    url.port !== '56432' ||
    !/^kapsora_test_[0-9a-f]{8}$/.test(name) ||
    !url.username ||
    expectedName !== name ||
    (url.searchParams.get('sslmode') ?? 'disable') !== 'disable' ||
    url.hash
  ) {
    throw new Error(
      'Target must be the explicitly named private dbtest database on 127.0.0.1:56432.',
    );
  }
  return {
    name,
    user: decodeURIComponent(url.username),
    password: decodeURIComponent(url.password),
  };
}

/** Whitelist host process basics; inherited libpq variables may redirect a connection. */
export function psqlEnvironment(parent, target) {
  const basics = Object.fromEntries(
    Object.entries(parent).filter(([key]) =>
      /^(path|systemroot|windir|temp|tmp|home|userprofile)$/i.test(key),
    ),
  );
  return {
    ...basics,
    PGHOST: '127.0.0.1',
    PGPORT: '56432',
    PGDATABASE: target.name,
    PGUSER: target.user,
    PGPASSWORD: target.password,
    PGSSLMODE: 'disable',
    PGCONNECT_TIMEOUT: '2',
    PGAPPNAME: 'kapsora-local-observation',
    PGOPTIONS: '-c default_transaction_read_only=on -c statement_timeout=1000 -c lock_timeout=750',
  };
}

export function observationBounds(rawCount, rawInterval) {
  const count = Number(rawCount ?? 8);
  const intervalMs = Number(rawInterval ?? 500);
  if (
    !Number.isInteger(count) ||
    count < 2 ||
    count > 20 ||
    !Number.isInteger(intervalMs) ||
    intervalMs < 100 ||
    intervalMs > 2000 ||
    (count - 1) * intervalMs > 30_000
  ) {
    throw new Error('Observation requires 2–20 samples, 100–2000 ms apart, at most 30 seconds.');
  }
  return { count, intervalMs };
}

export function cpuPercent(before, after) {
  if (
    !Array.isArray(before) ||
    !Array.isArray(after) ||
    before.length === 0 ||
    before.length !== after.length
  )
    return null;
  let busy = 0;
  let total = 0;
  for (let i = 0; i < before.length; i++) {
    const a = before[i]?.times;
    const b = after[i]?.times;
    if (!a || !b) return null;
    const idle = b.idle - a.idle;
    const all = Object.keys(b).reduce((sum, key) => sum + b[key] - a[key], 0);
    if (!Number.isFinite(idle) || !Number.isFinite(all) || idle < 0 || all < idle) return null;
    busy += all - idle;
    total += all;
  }
  return total > 0 ? Math.round((busy / total) * 10_000) / 100 : null;
}

export function parseDatabaseAggregate(stdout, expectedName) {
  if (typeof stdout !== 'string' || stdout.length > 4096)
    return { available: false, reason: 'invalid_aggregate' };
  let value;
  try {
    value = JSON.parse(stdout.trim());
  } catch {
    return { available: false, reason: 'invalid_aggregate' };
  }
  if (!value || value.database !== expectedName)
    return { available: false, reason: 'target_mismatch' };
  if (value.statsVisible !== true)
    return { available: false, reason: 'insufficient_stats_visibility' };
  if (
    !Number.isSafeInteger(value.lockWaiters) ||
    value.lockWaiters < 0 ||
    !Number.isSafeInteger(value.blockedSessions) ||
    value.blockedSessions < 0 ||
    value.blockedSessions > value.lockWaiters
  ) {
    return { available: false, reason: 'invalid_aggregate' };
  }
  return {
    available: true,
    lockWaiters: value.lockWaiters,
    blockedSessions: value.blockedSessions,
  };
}
