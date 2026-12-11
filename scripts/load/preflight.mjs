// Read-only dedicated-target census. This does not create data or authenticate users.
import { readFile, writeFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { spawnSync } from 'node:child_process';
import { validateFixture } from '../../tests/load/model.mjs';
import { validateOutputPath } from './runner-safety.mjs';
import { classifyCapacity, fixtureDigest, validateResources } from './preflight-model.mjs';

const fixturePath = resolve(process.env.KAPSORA_LOAD_FIXTURE ?? 'test-results/load/fixture.json');
const fixtureBytes = await readFile(fixturePath);
const fixture = validateFixture(JSON.parse(fixtureBytes), 'load');
if (
  fixture.environment.kind !== 'dedicated-load' ||
  process.env.KAPSORA_LOAD_TARGET_NAME !== fixture.environment.name
) {
  throw new Error('Name the exact dedicated-load target with KAPSORA_LOAD_TARGET_NAME.');
}
const resourcePath = process.env.KAPSORA_LOAD_RESOURCE_MANIFEST;
if (!resourcePath) throw new Error('KAPSORA_LOAD_RESOURCE_MANIFEST is required.');
const resources = validateResources(JSON.parse(await readFile(resolve(resourcePath), 'utf8')));
const rawURL = process.env.KAPSORA_LOAD_DATABASE_URL;
if (!rawURL)
  throw new Error('KAPSORA_LOAD_DATABASE_URL is required for an actual database census.');
let db;
try {
  db = new URL(rawURL);
} catch {
  throw new Error('Invalid dedicated-target database URL.');
}
if (!['postgres:', 'postgresql:'].includes(db.protocol) || !db.hostname || !db.pathname.slice(1)) {
  throw new Error('A PostgreSQL database URL is required.');
}
const sslmode = db.searchParams.get('sslmode') ?? 'require';
if (!['require', 'verify-full', 'verify-ca', 'disable'].includes(sslmode)) {
  throw new Error('Unsupported database sslmode for preflight.');
}

// Exact selected table counts, not planner estimates. Historical core is stated as
// its components so a future acceptance review can adjust the product definition.
const sql = `SELECT json_build_object(
 'hasGlobalCensusAuthority',(SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=current_user),
 'activePersons',(SELECT count(*) FROM party.person WHERE status='ACTIVE'),
 'activeEnrollments',(SELECT count(*) FROM benefit.enrollment WHERE status='ACTIVE' AND valid_period @> CURRENT_DATE),
 'serviceRequests',(SELECT count(*) FROM service.service_request),
 'statusEvents',(SELECT count(*) FROM workflow.status_event),
 'claims',(SELECT count(*) FROM claim.claim),
 'bookings',(SELECT count(*) FROM accommodation.booking),
 'invoices',(SELECT count(*) FROM billing.invoice),
 'historicalCoreRecords',
   (SELECT count(*) FROM service.service_request) +
   (SELECT count(*) FROM workflow.status_event) +
   (SELECT count(*) FROM claim.claim) +
   (SELECT count(*) FROM accommodation.booking) +
   (SELECT count(*) FROM billing.invoice),
 'memberSessions',(SELECT count(*) FROM iam.session s WHERE s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
   AND EXISTS (SELECT 1 FROM iam.tenant_membership m JOIN iam.access_grant g
     ON g.tenant_id=m.tenant_id AND g.tenant_membership_id=m.id AND g.scope_type='PERSON'
     WHERE m.actor_id=s.actor_id AND m.tenant_id=s.active_tenant_id AND m.membership_status='ACTIVE')),
 'staffSessions',(SELECT count(*) FROM iam.session s WHERE s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
   AND NOT EXISTS (SELECT 1 FROM iam.tenant_membership m JOIN iam.access_grant g
     ON g.tenant_id=m.tenant_id AND g.tenant_membership_id=m.id AND g.scope_type='PERSON'
     WHERE m.actor_id=s.actor_id AND m.tenant_id=s.active_tenant_id AND m.membership_status='ACTIVE')),
 'databaseBytes',pg_database_size(current_database()),
 'databaseMaxConnections',current_setting('max_connections')::integer,
 'databaseSharedBuffers',current_setting('shared_buffers')
)`;
const child = spawnSync(
  process.env.KAPSORA_PSQL_BIN ?? 'psql',
  ['-X', '-qAt', '-v', 'ON_ERROR_STOP=1', '-c', sql],
  {
    encoding: 'utf8',
    timeout: 90_000,
    maxBuffer: 20_000,
    env: {
      ...process.env,
      PGHOST: db.hostname,
      PGPORT: db.port || '5432',
      PGDATABASE: decodeURIComponent(db.pathname.slice(1)),
      PGUSER: decodeURIComponent(db.username),
      PGPASSWORD: decodeURIComponent(db.password),
      PGSSLMODE: sslmode,
      PGOPTIONS: '-c default_transaction_read_only=on -c statement_timeout=60000',
    },
  },
);
if (child.error || child.status !== 0) {
  throw new Error('Dedicated-target read-only census failed; inspect the target privately.');
}
let counts;
try {
  counts = JSON.parse(child.stdout.trim());
} catch {
  throw new Error('Dedicated-target census returned invalid aggregate JSON.');
}
if (counts.hasGlobalCensusAuthority !== true) {
  throw new Error('Census role must have global read authority; tenant RLS could hide rows.');
}
const capacity = classifyCapacity(counts, fixture, resources);
const output = await validateOutputPath(
  process.env.KAPSORA_LOAD_PREFLIGHT_OUTPUT ?? 'test-results/load/preflight.json',
);
const receipt = {
  schemaVersion: 1,
  kind: 'dedicated_load_preflight',
  observedAt: new Date().toISOString(),
  environment: fixture.environment.name,
  fixtureSha256: fixtureDigest(fixtureBytes),
  databaseObserved: true,
  resourceObserved: true,
  resources,
  counts,
  capacityReady: capacity.capacityReady,
  historicalCoreDefinition: [
    'service.service_request',
    'workflow.status_event',
    'claim.claim',
    'accommodation.booking',
    'billing.invoice',
  ],
  importApplyRehearsed: false,
  fullCapacityAccepted: false,
};
await writeFile(output, JSON.stringify(receipt, null, 2) + '\n', { mode: 0o600 });
console.log(
  `Read-only preflight recorded for ${fixture.environment.name}; capacity gate: ${capacity.capacityReady ? 'ready' : 'open'}.`,
);
