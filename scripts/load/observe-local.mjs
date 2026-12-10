// Opt-in local lock and whole-machine resource diagnostic. No application telemetry.
import { spawn } from 'node:child_process';
import { writeFile } from 'node:fs/promises';
import { cpus, freemem, totalmem } from 'node:os';
import { performance } from 'node:perf_hooks';
import { validateOutputPath } from './runner-safety.mjs';
import {
  cpuPercent,
  observationBounds,
  parseDatabaseAggregate,
  psqlEnvironment,
  validateObservationTarget,
} from './observation-model.mjs';

const SQL = `WITH authority AS (
 SELECT (rolsuper OR pg_has_role(current_user,'pg_read_all_stats','USAGE')) AS visible
 FROM pg_roles WHERE rolname=current_user
), waits AS (
 SELECT count(*)::integer AS lock_waiters,
        count(*) FILTER (WHERE cardinality(pg_blocking_pids(pid)) > 0)::integer AS blocked_sessions
 FROM pg_stat_activity
 WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock'
)
SELECT json_build_object('database',current_database(),
 'statsVisible',(SELECT visible FROM authority),
 'lockWaiters',CASE WHEN (SELECT visible FROM authority) THEN (SELECT lock_waiters FROM waits) END,
 'blockedSessions',CASE WHEN (SELECT visible FROM authority) THEN (SELECT blocked_sessions FROM waits) END)`;

const target = validateObservationTarget(
  process.env.KAPSORA_OBSERVE_DATABASE_URL,
  process.env.KAPSORA_OBSERVE_EXPECT_DB,
);
const { count, intervalMs } = observationBounds(
  process.env.KAPSORA_OBSERVE_SAMPLES,
  process.env.KAPSORA_OBSERVE_INTERVAL_MS,
);
const output = await validateOutputPath(
  process.env.KAPSORA_OBSERVE_OUTPUT ?? 'test-results/load/local-observation.json',
);
const psql = process.env.KAPSORA_PSQL_BIN ?? 'psql';
let interrupted = false;
let activeChild = null;
const interrupt = () => {
  interrupted = true;
  activeChild?.kill('SIGKILL');
};
process.on('SIGINT', interrupt);
process.on('SIGTERM', interrupt);

function queryAggregate() {
  return new Promise((resolve) => {
    let stdout = '';
    let overflow = false;
    let timedOut = false;
    let settled = false;
    let proc;
    let timer;
    let reapTimer;
    const done = (result) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      clearTimeout(reapTimer);
      if (activeChild === proc) activeChild = null;
      resolve(result);
    };
    try {
      proc = spawn(psql, ['-X', '-qAt', '-v', 'ON_ERROR_STOP=1', '-c', SQL], {
        windowsHide: true,
        stdio: ['ignore', 'pipe', 'ignore'],
        env: psqlEnvironment(process.env, target),
      });
    } catch {
      resolve({ available: false, reason: 'query_failed' });
      return;
    }
    activeChild = proc;
    timer = setTimeout(() => {
      timedOut = true;
      proc.kill();
      // Do not start another sample if the prior process cannot be reaped.
      reapTimer = setTimeout(() => {
        proc.kill('SIGKILL');
        proc.stdout.destroy();
        proc.unref();
        done({ available: false, reason: 'process_not_closed', fatal: true });
      }, 1000);
    }, 2500);
    proc.stdout.on('data', (bytes) => {
      if (overflow) return;
      stdout += bytes.toString('utf8');
      if (stdout.length > 4096) {
        overflow = true;
        proc.kill();
      }
    });
    proc.on('error', () => done({ available: false, reason: 'query_failed' }));
    proc.on('close', (code) =>
      done(
        code === 0 && !overflow && !timedOut
          ? parseDatabaseAggregate(stdout, target.name)
          : {
              available: false,
              reason: timedOut ? 'query_timeout' : overflow ? 'invalid_aggregate' : 'query_failed',
            },
      ),
    );
  });
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const startedAt = new Date().toISOString();
const start = performance.now();
const samples = [];
let previousCPU = null;
let previousCPUAt = null;
try {
  for (let index = 0; index < count && !interrupted; index++) {
    const scheduledMs = index * intervalMs;
    const delay = scheduledMs - (performance.now() - start);
    if (delay > 0) await sleep(delay);
    if (interrupted || performance.now() - start > 65_000) break;
    const sampledAt = new Date().toISOString();
    const elapsedMs = Math.round(performance.now() - start);
    const currentCPU = cpus();
    const currentCPUAt = performance.now();
    const busy = previousCPU === null ? null : cpuPercent(previousCPU, currentCPU);
    const machine = {
      scope: 'whole_machine',
      cpuIntervalMs: previousCPUAt === null ? null : Math.round(currentCPUAt - previousCPUAt),
      cpuBusyPercent: busy,
      cpuUnavailableReason:
        busy === null
          ? previousCPU === null
            ? 'first_sample_no_interval'
            : 'invalid_cpu_counters'
          : null,
      memoryTotalBytes: totalmem(),
      memoryFreeBytes: freemem(),
    };
    previousCPU = currentCPU;
    previousCPUAt = currentCPUAt;
    const database = await queryAggregate();
    samples.push({ index, sampledAt, elapsedMs, machine, database });
    if (database.fatal) break;
  }
} finally {
  process.off('SIGINT', interrupt);
  process.off('SIGTERM', interrupt);
}
const receipt = {
  schemaVersion: 1,
  kind: 'local_lock_resource_observation',
  diagnosticOnly: true,
  capacityAccepted: false,
  target: 'private_dbtest_127.0.0.1_56432',
  startedAt,
  endedAt: new Date().toISOString(),
  requestedSamples: count,
  intervalMs,
  interrupted,
  samples,
};
await writeFile(output, JSON.stringify(receipt, null, 2) + '\n', { mode: 0o600 });
console.log(
  `Local diagnostic recorded ${samples.length} samples; unavailable database samples: ${samples.filter((s) => !s.database.available).length}.`,
);
if (interrupted) process.exitCode = 130;
else if (samples.length !== count || samples.every((s) => !s.database.available))
  process.exitCode = 2;
