import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { copyFile, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import {
  cpuPercent,
  observationBounds,
  parseDatabaseAggregate,
  psqlEnvironment,
  validateObservationTarget,
} from '../../scripts/load/observation-model.mjs';

const name = 'kapsora_test_1a2b3c4d';

describe('local observation boundary and aggregate model', () => {
  it('requires an exact, explicitly named dbtest database on private loopback PG', () => {
    const url = `postgres://postgres:secret@127.0.0.1:56432/${name}?sslmode=disable`;
    assert.deepEqual(validateObservationTarget(url, name), {
      name,
      user: 'postgres',
      password: 'secret',
    });
    for (const changed of [
      url.replace('127.0.0.1', 'localhost'),
      url.replace('56432', '5432'),
      url.replace(name, 'kapsora'),
      url.replace(name, 'postgres'),
      url.replace('sslmode=disable', 'sslmode=require'),
      url + '#fragment',
    ])
      assert.throws(() => validateObservationTarget(changed, name), /private dbtest/);
    assert.throws(() => validateObservationTarget(url, 'another_db'), /private dbtest/);
    assert.throws(() => validateObservationTarget(undefined, name), /required/);
  });

  it('bounds count, interval and total schedule', () => {
    assert.deepEqual(observationBounds(undefined, undefined), { count: 8, intervalMs: 500 });
    assert.deepEqual(observationBounds('20', '100'), { count: 20, intervalMs: 100 });
    for (const [count, interval] of [
      [1, 500],
      [21, 500],
      [3.5, 500],
      [3, 99],
      [3, 2001],
      [20, 2000],
    ])
      assert.throws(() => observationBounds(count, interval), /Observation requires/);
  });

  it('never inherits libpq host, service, password file or option overrides', () => {
    const env = psqlEnvironment(
      {
        Path: 'system-path',
        PGHOSTADDR: '203.0.113.7',
        PGSERVICE: 'hosted',
        PGSERVICEFILE: 'elsewhere',
        PGPASSFILE: 'elsewhere',
        PGOPTIONS: '-c statement_timeout=0',
        PGPORT: '5432',
        KAPSORA_LOAD_PASSWORD: 'private',
      },
      { name, user: 'postgres', password: 'synthetic' },
    );
    assert.equal(env.Path, 'system-path');
    assert.equal(env.PGHOST, '127.0.0.1');
    assert.equal(env.PGPORT, '56432');
    assert.equal(env.PGDATABASE, name);
    assert.equal(env.PGOPTIONS.includes('statement_timeout=1000'), true);
    for (const key of [
      'PGHOSTADDR',
      'PGSERVICE',
      'PGSERVICEFILE',
      'PGPASSFILE',
      'KAPSORA_LOAD_PASSWORD',
    ])
      assert.equal(Object.hasOwn(env, key), false);
  });

  it('reports insufficient stats visibility and malformed counts as unavailable, never zero', () => {
    assert.deepEqual(
      parseDatabaseAggregate(
        JSON.stringify({
          database: name,
          statsVisible: false,
          lockWaiters: 0,
          blockedSessions: 0,
        }),
        name,
      ),
      { available: false, reason: 'insufficient_stats_visibility' },
    );
    assert.deepEqual(
      parseDatabaseAggregate(
        JSON.stringify({
          database: name,
          statsVisible: true,
          lockWaiters: 2,
          blockedSessions: 1,
        }),
        name,
      ),
      { available: true, lockWaiters: 2, blockedSessions: 1 },
    );
    for (const bad of [
      '{}',
      'not json',
      JSON.stringify({ database: 'other', statsVisible: true, lockWaiters: 0, blockedSessions: 0 }),
      JSON.stringify({ database: name, statsVisible: true, lockWaiters: null, blockedSessions: 0 }),
      JSON.stringify({ database: name, statsVisible: true, lockWaiters: 0, blockedSessions: 1 }),
      'x'.repeat(4097),
    ])
      assert.equal(parseDatabaseAggregate(bad, name).available, false);
  });

  it('uses CPU counter deltas and treats absent or invalid counters as unavailable', () => {
    const before = [{ times: { user: 10, nice: 0, sys: 10, idle: 80, irq: 0 } }];
    const after = [{ times: { user: 30, nice: 0, sys: 20, idle: 150, irq: 0 } }];
    assert.equal(cpuPercent(before, after), 30);
    assert.equal(cpuPercent(before, before), null);
    assert.equal(cpuPercent(before, []), null);
    assert.equal(cpuPercent(after, before), null);
  });
});

it('bounds a stalled helper process and omits raw query and credential markers', async () => {
  const temp = await mkdtemp(join(tmpdir(), 'kapsora-observation-helper-'));
  const source = join(temp, 'fake.go');
  const binary = join(temp, process.platform === 'win32' ? 'fake.exe' : 'fake');
  const markerBinary = join(temp, process.platform === 'win32' ? 'marker.exe' : 'marker');
  const output = resolve('test-results/load', `observation-helper-${randomUUID()}.json`);
  const marker = 'RAW_QUERY_SECRET_MARKER';
  try {
    await writeFile(
      source,
      `package main
import ("fmt"; "os"; "strings"; "time")
func main() { if strings.Contains(os.Args[0], "marker") { fmt.Print("${marker} SELECT pg_stat_activity"); return }; time.Sleep(60*time.Second) }
`,
    );
    const built = spawnSync('go', ['build', '-o', binary, source], {
      encoding: 'utf8',
      timeout: 30_000,
    });
    assert.equal(built.status, 0, 'fake helper compiles');
    await copyFile(binary, markerBinary);
    const common = {
      ...process.env,
      KAPSORA_OBSERVE_DATABASE_URL: `postgres://observer:credential_marker@127.0.0.1:56432/${name}?sslmode=disable`,
      KAPSORA_OBSERVE_EXPECT_DB: name,
      KAPSORA_OBSERVE_SAMPLES: '2',
      KAPSORA_OBSERVE_INTERVAL_MS: '100',
      KAPSORA_OBSERVE_OUTPUT: output,
      KAPSORA_PSQL_BIN: binary,
    };
    const cli = resolve('scripts/load/observe-local.mjs');
    const timed = spawnSync(process.execPath, [cli], {
      cwd: resolve('.'),
      env: common,
      encoding: 'utf8',
      timeout: 12_000,
    });
    assert.equal(timed.status, 2, 'all timed-out queries are unavailable');
    let receipt = JSON.parse(await readFile(output, 'utf8'));
    assert.equal(receipt.samples.length, 2);
    assert.deepEqual(
      receipt.samples.map((sample) => sample.database.reason),
      ['query_timeout', 'query_timeout'],
    );
    const raw = await readFile(output, 'utf8');
    assert.equal(raw.includes('credential_marker'), false);
    assert.equal(raw.includes('SELECT'), false);
    const marked = spawnSync(process.execPath, [cli], {
      cwd: resolve('.'),
      env: { ...common, KAPSORA_PSQL_BIN: markerBinary },
      encoding: 'utf8',
      timeout: 12_000,
    });
    assert.equal(marked.status, 2);
    receipt = JSON.parse(await readFile(output, 'utf8'));
    assert.deepEqual(
      receipt.samples.map((sample) => sample.database.reason),
      ['invalid_aggregate', 'invalid_aggregate'],
    );
    assert.equal((await readFile(output, 'utf8')).includes(marker), false);
    // Windows child.kill(SIGTERM) uses TerminateProcess and cannot deliver a
    // catchable signal. POSIX delivery exercises the receipt-producing handler.
    if (process.platform !== 'win32') {
      const cancelled = spawn(process.execPath, [cli], {
        cwd: resolve('.'),
        env: common,
        stdio: 'ignore',
        windowsHide: true,
      });
      await new Promise((resolve) => setTimeout(resolve, 250));
      cancelled.kill('SIGTERM');
      const cancelExit = await new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error('cancel did not stop promptly')), 5000);
        cancelled.once('close', (code) => {
          clearTimeout(timer);
          resolve(code);
        });
      });
      assert.equal(cancelExit, 130);
      receipt = JSON.parse(await readFile(output, 'utf8'));
      assert.equal(receipt.interrupted, true);
      assert.ok(receipt.samples.length < receipt.requestedSamples);
    }
  } finally {
    await rm(output, { force: true });
    await rm(temp, { recursive: true, force: true });
  }
});
