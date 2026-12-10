import { readFile, writeFile, rm } from 'node:fs/promises';
import { resolve } from 'node:path';
import { randomUUID, createHash } from 'node:crypto';
import { spawnSync, execFileSync } from 'node:child_process';
import {
  validateFixture,
  selectedWorkloads,
  validateSmokeTarget,
  validateApplyRehearsal,
  validateLoginSetupFeasibility,
} from '../../tests/load/model.mjs';
import { validateOutputPath, k6TimeoutMs } from './runner-safety.mjs';
import { fixtureDigest, validatePreflight } from './preflight-model.mjs';

const mode = process.argv[2] ?? 'smoke';
const fixturePath = resolve(process.env.KAPSORA_LOAD_FIXTURE ?? 'test-results/load/fixture.json');
const fixture = validateFixture(JSON.parse(await readFile(fixturePath, 'utf8')), mode);
if (mode === 'load') {
  const receiptPath = resolve(
    process.env.KAPSORA_LOAD_PREFLIGHT ?? 'test-results/load/preflight.json',
  );
  const receipt = JSON.parse(await readFile(receiptPath, 'utf8'));
  validatePreflight(receipt, fixture, fixtureDigest(await readFile(fixturePath)));
}
const workloads = selectedWorkloads(process.env.KAPSORA_LOAD_WORKLOADS, mode);
if (mode === 'load') validateLoginSetupFeasibility(fixture, workloads);
if (mode === 'smoke') validateSmokeTarget(fixture, workloads);
if (process.env.KAPSORA_LOAD_IMPORT_APPLY_REHEARSAL) {
  if (process.env.KAPSORA_LOAD_IMPORT_APPLY_REHEARSAL !== '1')
    throw new Error('KAPSORA_LOAD_IMPORT_APPLY_REHEARSAL must be 1 when set.');
  validateApplyRehearsal(fixture, mode, workloads, process.env.KAPSORA_LOAD_TARGET_NAME);
}
if (!process.env.KAPSORA_LOAD_PASSWORD) throw new Error('KAPSORA_LOAD_PASSWORD is required.');
if (process.env.K6_HTTP_DEBUG || process.env.K6_OUT) {
  throw new Error('HTTP debug and external/raw metric output are disabled for this runner.');
}
const output = await validateOutputPath(
  process.env.KAPSORA_LOAD_OUTPUT ?? `test-results/load/${mode}-summary.json`,
);
for (const setting of [
  'K6_DURATION',
  'K6_ITERATIONS',
  'K6_VUS',
  'K6_STAGES',
  'K6_EXECUTION_SEGMENT',
]) {
  if (process.env[setting])
    throw new Error(`Remove ${setting}; workload settings belong in the fixture profile.`);
}
const bundled =
  process.platform === 'win32'
    ? 'tools/k6/k6-v2.2.0-windows-amd64/k6.exe'
    : 'tools/k6/k6-v2.2.0-linux-amd64/k6';
const executable = process.env.KAPSORA_K6_BIN ?? resolve(bundled);
const version = execFileSync(executable, ['version'], { encoding: 'utf8' });
if (!/\bv2\.2\.0\b/.test(version)) throw new Error('Install the pinned k6 v2.2.0 before running.');
const revision = execFileSync('git', ['rev-parse', 'HEAD'], { encoding: 'utf8' }).trim();
const workloadHash = createHash('sha256');
for (const path of [
  'tests/load/model.mjs',
  'tests/load/client.js',
  'tests/load/scenarios.js',
  'scripts/load/run.mjs',
  'scripts/load/runner-safety.mjs',
  'scripts/load/preflight-model.mjs',
]) {
  workloadHash.update(path);
  workloadHash.update(await readFile(path));
}
const dirty = execFileSync('git', ['status', '--porcelain'], { encoding: 'utf8' }).trim() !== '';
const runId = randomUUID();
const fixtureSha256 = createHash('sha256')
  .update(await readFile(fixturePath))
  .digest('hex');
const workloadSha256 = workloadHash.digest('hex');
console.log(`KAPSORA ${mode}: ${fixture.environment.name}. Results: ${output}`);
await rm(output, { force: true });
const result = spawnSync(executable, ['run', '--quiet', 'tests/load/scenarios.js'], {
  stdio: 'inherit',
  timeout: k6TimeoutMs(mode),
  env: {
    ...process.env,
    KAPSORA_LOAD_MODE: mode,
    KAPSORA_LOAD_FIXTURE: fixturePath.replaceAll('\\', '/'),
    KAPSORA_LOAD_OUTPUT: output.replaceAll('\\', '/'),
    KAPSORA_LOAD_RUN_ID: runId,
    KAPSORA_LOAD_REVISION: revision,
    KAPSORA_LOAD_FIXTURE_SHA256: fixtureSha256,
    KAPSORA_LOAD_WORKLOAD_SHA256: workloadSha256,
    KAPSORA_LOAD_TREE_DIRTY: String(dirty),
  },
});
const timedOut = result.error?.code === 'ETIMEDOUT';
const exitCode = timedOut ? 124 : (result.status ?? 1);
try {
  const report = JSON.parse(await readFile(output, 'utf8'));
  report.processExitCode = exitCode;
  report.runCompletedSuccessfully = exitCode === 0;
  report.fullCapacityAccepted = false;
  report.processTimedOut = timedOut;
  await writeFile(output, JSON.stringify(report, null, 2) + '\n');
} catch (error) {
  if (exitCode === 0) throw error;
  // A timed-out or failed process may not call handleSummary. Keep a small,
  // credential-free failure receipt with exact input identity and exit status.
  await writeFile(
    output,
    JSON.stringify(
      {
        schemaVersion: 1,
        mode,
        runId,
        environment: fixture.environment.name,
        coveredWorkloads: workloads,
        omittedWorkloads: ['read', 'write', 'eligibility', 'hold', 'import'].filter(
          (name) => !workloads.includes(name),
        ),
        revision,
        workingTreeDirty: dirty,
        fixtureSha256,
        workloadSha256,
        processExitCode: exitCode,
        processTimedOut: timedOut,
        runCompletedSuccessfully: false,
        fullCapacityAccepted: false,
        failure: timedOut ? 'process_timeout' : 'process_failed_without_summary',
      },
      null,
      2,
    ) + '\n',
  );
  console.error('The failed run produced a minimal aggregate failure report.');
}
process.exitCode = exitCode;
