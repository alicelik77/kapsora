import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, rm, symlink, unlink } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { validateOutputPath, k6TimeoutMs } from '../../scripts/load/runner-safety.mjs';
import {
  balanceSnapshot,
  canonicalDecimal,
  sameSnapshot,
  selectedWorkloads,
  exactJSON,
  csvForRows,
  validateFixture,
  optionsFor,
  uniqueAccounts,
  validateSmokeTarget,
  validateApplyRehearsal,
  importRowsReconciled,
  boundedRetryAfterSeconds,
  rethrowAfterAuthCleanup,
  validateLoginSetupFeasibility,
  LOGIN_SETUP_BUDGET_SECONDS,
  LOGIN_DELAY_SECONDS,
} from './model.mjs';

function fixture() {
  const account = { username: 'synthetic', app: 'backoffice', tenantId: 'synthetic-tenant' };
  return {
    version: 1,
    synthetic: true,
    baseUrl: 'http://127.0.0.1:8090',
    environment: { name: 'unit', kind: 'local' },
    cases: {
      read: [{ ...account, path: '/api/v1/organizations?limit=25' }],
      write: [{ ...account, body: {} }],
      eligibility: [{ ...account, body: {} }],
      hold: [{ ...account, body: {}, search: {} }],
      import: [{ ...account, body: {}, rows: 5 }],
    },
  };
}

describe('load evidence and configuration', () => {
  it('bounds import apply rehearsal to the exact disposable target and five small flows', () => {
    const f = fixture();
    f.environment.kind = 'disposable';
    assert.doesNotThrow(() =>
      validateApplyRehearsal(
        f,
        'smoke',
        ['read', 'write', 'eligibility', 'hold', 'import'],
        'unit',
      ),
    );
    assert.throws(
      () =>
        validateApplyRehearsal(
          f,
          'smoke',
          ['read', 'write', 'eligibility', 'hold', 'import'],
          'different',
        ),
      /exact/,
    );
    f.cases.import[0].rows = 6;
    assert.throws(
      () =>
        validateApplyRehearsal(
          f,
          'smoke',
          ['read', 'write', 'eligibility', 'hold', 'import'],
          'unit',
        ),
      /at-most-five/,
    );
  });
  it('bounds the k6 process beyond setup, schedule and teardown', () => {
    assert.equal(k6TimeoutMs('smoke'), 300000);
    assert.equal(k6TimeoutMs('load'), 2760000);
    assert.throws(() => k6TimeoutMs('other'), /Mode/);
  });
  it('rejects physical report directory escapes and a symlinked report file', async (t) => {
    const workspace = await mkdtemp(join(tmpdir(), 'kapsora-load-output-'));
    const root = join(workspace, 'reports');
    const outside = join(workspace, 'outside');
    const jump = join(root, 'jump');
    const leaf = join(root, 'linked.json');
    try {
      await mkdir(root);
      await mkdir(outside);
      assert.equal(
        await validateOutputPath(join(root, 'inside', 'summary.json'), root),
        resolve(root, 'inside', 'summary.json'),
      );
      await assert.rejects(
        validateOutputPath(join(outside, 'summary.json'), root),
        /under test-results/,
      );
      try {
        await symlink(outside, jump, process.platform === 'win32' ? 'junction' : 'dir');
        await symlink(join(outside, 'target.json'), leaf, 'file');
      } catch (error) {
        if (error.code === 'EPERM' || error.code === 'EACCES') {
          t.diagnostic('symlinks unavailable on this host; ordinary path checks passed');
          return;
        }
        throw error;
      }
      await assert.rejects(validateOutputPath(join(jump, 'summary.json'), root), /physical/);
      await assert.rejects(validateOutputPath(leaf, root), /symbolic link/);
    } finally {
      await unlink(leaf).catch((error) => {
        if (error.code !== 'ENOENT') throw error;
      });
      await unlink(jump).catch((error) => {
        if (error.code !== 'ENOENT') throw error;
      });
      await rm(workspace, { recursive: true, force: true });
    }
  });
  it('allows an explicitly partial smoke but never silently drops a load workload', () => {
    assert.deepEqual(selectedWorkloads('read,hold', 'smoke'), ['read', 'hold']);
    assert.throws(() => selectedWorkloads('read,hold', 'load'), /all five/);
    assert.throws(() => selectedWorkloads('read,read', 'smoke'), /distinct/);
  });
  it('refuses a full load against an ordinary local fixture', () => {
    assert.throws(() => validateFixture(fixture(), 'load'), /designated/);
    assert.equal(validateFixture(fixture(), 'smoke').synthetic, true);
  });
  it('allows mutation smoke only on a designated disposable target', () => {
    const f = fixture();
    assert.doesNotThrow(() => validateSmokeTarget(f, ['read']));
    assert.throws(() => validateSmokeTarget(f, ['read', 'import']), /disposable/);
    f.environment.kind = 'disposable';
    assert.doesNotThrow(() => validateSmokeTarget(f, ['read', 'import']));
  });
  it('rejects missing work, embedded passwords, credentials in the URL and unsafe read URLs', () => {
    for (const modify of [
      (f) => {
        f.cases.hold = [];
      },
      (f) => {
        f.cases.read[0].password = 'synthetic-password';
      },
      (f) => {
        f.cases.write[0].body.nested = { csrfToken: 'synthetic-token' };
      },
      (f) => {
        f.baseUrl = 'http://user:password@localhost';
      },
      (f) => {
        f.cases.read[0].path = '/api/v1/people/search-by-identifier?identifier=synthetic';
      },
    ]) {
      const f = fixture();
      modify(f);
      assert.throws(() => validateFixture(f, 'smoke'));
    }
  });
  it('does not count one reused account as thousands of authenticated sessions', () => {
    assert.equal(uniqueAccounts(fixture()).length, 1);
  });
  it('rejects login pacing that cannot fit the setup window', () => {
    const f = fixture();
    const three = (n) =>
      Array.from({ length: n }, (_, i) => ({
        username: `synthetic-${i}`,
        app: 'backoffice',
        tenantId: 'synthetic-tenant',
      }));
    for (const workload of Object.keys(f.cases)) f.cases[workload] = three(3);
    assert.deepEqual(validateLoginSetupFeasibility(f, Object.keys(f.cases)), {
      contexts: 3,
      minimumSeconds: 3 * LOGIN_DELAY_SECONDS,
    });
    const boundary = LOGIN_SETUP_BUDGET_SECONDS / LOGIN_DELAY_SECONDS;
    for (const workload of Object.keys(f.cases)) f.cases[workload] = three(boundary - 1);
    assert.equal(validateLoginSetupFeasibility(f, Object.keys(f.cases)).contexts, boundary - 1);
    for (const workload of Object.keys(f.cases)) f.cases[workload] = three(boundary);
    assert.throws(
      () => validateLoginSetupFeasibility(f, Object.keys(f.cases)),
      /rejected before login/,
    );
    for (const workload of Object.keys(f.cases)) f.cases[workload] = three(5200);
    assert.throws(
      () => validateLoginSetupFeasibility(f, Object.keys(f.cases)),
      /5200 distinct logins.*rejected before login/,
    );

    assert.equal(optionsFor('smoke').setupTimeout, `${LOGIN_SETUP_BUDGET_SECONDS}s`);
  });
  it('bounds preflight login backoff to a valid server Retry-After', () => {
    assert.equal(boundedRetryAfterSeconds('6'), 6);
    for (const raw of [undefined, '0', '-1', '1.5', '31', '100000000000000000'])
      assert.throws(() => boundedRetryAfterSeconds(raw), /Retry-After/);
  });
  it('logs out a known setup session and keeps the original authentication failure', () => {
    const original = new Error('switch failed');
    let logouts = 0;
    let cleanupFailures = 0;
    assert.throws(
      () =>
        rethrowAfterAuthCleanup(
          original,
          true,
          () => {
            logouts++;
            throw new Error('logout failed');
          },
          () => {
            cleanupFailures++;
          },
        ),
      (error) => error === original,
    );
    assert.equal(logouts, 1);
    assert.equal(cleanupFailures, 1);
    assert.throws(
      () =>
        rethrowAfterAuthCleanup(
          original,
          false,
          () => {
            logouts++;
          },
          () => {
            cleanupFailures++;
          },
        ),
      (error) => error === original,
    );
    assert.equal(logouts, 1);
  });
  it('keeps smoke small and requires every workload to complete', () => {
    const options = optionsFor('smoke');
    assert.equal(Object.keys(options.scenarios).length, 5);
    for (const scenario of Object.values(options.scenarios)) {
      assert.equal(scenario.iterations, 1);
      assert.equal(scenario.vus, 1);
    }
    assert.deepEqual(options.thresholds.cleanup_failures, ['count==0']);
    assert.deepEqual(options.thresholds['workflows_completed{workload:hold}'], ['count>0']);
    assert.equal(options.systemTags.includes('url'), false);
  });
  it('measures requests separately from scheduled workflows and fails on dropped work', () => {
    const f = fixture();
    const profile = Object.fromEntries(
      Object.keys(f.cases).map((name) => [name, { rate: 1, maxVUs: 1 }]),
    );
    const options = optionsFor('load', profile);
    assert.deepEqual(options.thresholds.measured_api_requests, ['count>=180000']);
    assert.deepEqual(options.thresholds.dropped_iterations, ['count==0']);
    assert.throws(() => optionsFor('load'), /Specify/);
  });
});

describe('exact reconciliation', () => {
  it('ignores object key reordering during k6 setup serialization but catches value changes', () => {
    assert.equal(
      sameSnapshot(
        { availableRooms: 5, balances: [{ id: 'a', reserved: '0' }] },
        { balances: [{ reserved: '0', id: 'a' }], availableRooms: 5 },
      ),
      true,
    );
    assert.equal(sameSnapshot({ reserved: '0' }, { reserved: '1' }), false);
  });
  it('compares decimal values without treating harmless scale changes as lost money', () => {
    assert.equal(canonicalDecimal('10.000000'), canonicalDecimal('10'));
    assert.equal(canonicalDecimal('1.000e-6'), '0.000001');
    assert.equal(canonicalDecimal('-0.00'), '0');
    assert.equal(canonicalDecimal('1.2e3'), '1200');
  });
  it('preserves decimal differences beyond Number precision and leaves quoted values alone', () => {
    const before =
      '{"items":[{"id":"a","available":9007199254740993.000001,"reserved":0,"consumed":0,"expired":0,"totalGranted":9007199254740993.000001}]}';
    const after = before.replaceAll('9007199254740993.000001', '9007199254740993.000002');
    assert.notDeepEqual(balanceSnapshot(before), balanceSnapshot(after));
    assert.equal(balanceSnapshot(before)[0].available, '9007199254740993.000001');
    assert.equal(exactJSON('{"text":"a \\"12\\" value","number":12}').text, 'a "12" value');
  });
  it('refuses malformed JSON instead of silently normalizing it', () => {
    assert.throws(() => exactJSON('{"value":01}'));
  });
  it('generates parseable synthetic CSV rows with checksum-valid identifiers', () => {
    const rows = csvForRows(5, 'load-unit', '2026-09-13', 'DEMO_STANDARD').trim().split('\n');
    assert.equal(rows.length, 6);
    for (const row of rows.slice(1)) {
      const fields = row.split(',');
      assert.equal(fields.length, 15);
      assert.equal(fields[9], 'PRINCIPAL');
      // The provisioned baseline has MEMBER_NO but no optional EMPLOYEE_NO type.
      assert.equal(fields[8], '');
      const digits = fields[6].split('').map(Number);
      assert.equal(digits.length, 11);
      assert.equal(digits.slice(0, 10).reduce((sum, digit) => sum + digit, 0) % 10, digits[10]);
    }
  });
  it('requires every synthetic import row to appear in validation counters', () => {
    const batch = { rowCount: 5, counters: { valid: 5, invalid: 0, conflict: 0 } };
    assert.equal(importRowsReconciled(batch, 5), true);
    assert.equal(
      importRowsReconciled({ ...batch, counters: { ...batch.counters, valid: 4 } }, 5),
      false,
    );
    assert.equal(
      importRowsReconciled({ ...batch, counters: { ...batch.counters, conflict: 1 } }, 5),
      false,
    );
  });
});
