import { copyFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { Actor as HostedActor } from './real-api-actor';

export { HostedActor };
export { signIn } from './local-lodging-acceptance-support';
export const origin = process.env['E2E_EXISTING_UI_URL'] ?? '';
export const fixtureDirectory =
  process.env['KAPSORA_COMPOSED_FIXTURE'] ?? 'tmp/composed-browser-fixture';
export const evidenceDirectory = join(fixtureDirectory, 'evidence');

export function readCohort() {
  if (new URL(origin).hostname !== '127.0.0.1') throw new Error('loopback fixture required');
  return JSON.parse(readFileSync(join(fixtureDirectory, 'cohort.json'), 'utf8')) as {
    runId: string;
    today: string;
    tenantId: string;
    health: {
      personId: string;
      enrollmentId: string;
      programId: string;
      providerOrganizationId: string;
    };
  };
}

export function recordEvidence(name: string, value: unknown) {
  mkdirSync(evidenceDirectory, { recursive: true });
  writeFileSync(join(evidenceDirectory, name + '.json'), JSON.stringify(value, null, 2));
}

// The API fixture has no ClamAV daemon. Promote only a PDF uploaded by this
// isolated test after verifying the exact stored bytes against the DB hash.
export function promoteSyntheticDocument(documentId: string) {
  if (!/^[0-9a-f-]{36}$/.test(documentId)) throw new Error('invalid synthetic document ID');
  const manifest = JSON.parse(
    readFileSync(join(fixtureDirectory, 'runtime.secret.json'), 'utf8'),
  ) as {
    adminURL: string;
    home: string;
  };
  const psql =
    process.env['KAPSORA_COMPOSED_PSQL'] ??
    (process.platform === 'win32' ? 'C:\\Program Files\\PostgreSQL\\18\\bin\\psql.exe' : 'psql');
  const query = (sql: string) =>
    execFileSync(psql, [manifest.adminURL, '-v', 'ON_ERROR_STOP=1', '-Atc', sql], {
      encoding: 'utf8',
    }).trim();
  const row = query(
    `select object_key||'|'||encode(sha256,'hex')||'|'||scan_status from document.object where id='${documentId}'`,
  ).split('|');
  if (row.length !== 3) throw new Error('fixture document not found');
  const [key, expected, status] = row;
  if (!key || !expected || !['SCANNING', 'CLEAN'].includes(status!))
    throw new Error('fixture document state invalid');
  const source = join(manifest.home, 'storage', status === 'CLEAN' ? 'secure' : 'quarantine', key);
  if (!existsSync(source)) throw new Error('fixture object bytes missing');
  const hash = (path: string) => createHash('sha256').update(readFileSync(path)).digest('hex');
  if (hash(source) !== expected) throw new Error('fixture object hash mismatch');
  if (status === 'SCANNING') {
    const target = join(manifest.home, 'storage', 'secure', key);
    copyFileSync(source, target);
    if (hash(target) !== expected) throw new Error('fixture secure copy hash mismatch');
    const changed = query(
      `update document.object set bucket='secure',scan_status='CLEAN',updated_at=clock_timestamp(),row_version=row_version+1 where id='${documentId}' and scan_status='SCANNING' returning scan_status`,
    );
    if (changed.replace(/\r\n/g, '\n') !== 'CLEAN\nUPDATE 1')
      throw new Error('fixture scan state did not change once');
  }
}
