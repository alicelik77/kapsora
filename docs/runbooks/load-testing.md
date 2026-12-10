# Load testing

This is the tooling slice of [WP-I10-02](../delegation/WP-I10-02-load-performance.md).
Never run mutating load preparation or smoke against the durable native demo, a hosted
customer/demo site, `bioindex.net`, or the durable development API on port 8090. Use either
the opt-in integration smoke below, which creates and drops its own private disposable database
and in-process server, or an explicitly designated disposable/dedicated-load target. On the
manual-target path, staged rows, cancelled requests and audit entries remain in that target as
evidence after a run.

## Private disposable five-flow smoke

The opt-in integration test creates a private `dbtest` database and in-process panel runtime,
then runs fixture preparation and all five workflows through Node/k6. It does not use the
durable native demo, its API endpoint or the hosted site. It requires `KAPSORA_TEST_ADMIN_DATABASE_URL`
from the local test-admin configuration in `.env`; the value is read by the helper and never
printed. From a PowerShell session in the repository root:

```powershell
. .\scripts\native\_common.ps1
Import-DotEnv
$env:KAPSORA_RUN_LOAD_SMOKE_TEST = '1'
go test -timeout 20m ./internal/app/server -run '^TestDisposableFiveFlowLoadSmoke$' -count=1 -v
Remove-Item Env:KAPSORA_RUN_LOAD_SMOKE_TEST
```

The test-generated aggregate is under ignored `test-results/load/` and names the disposable
database only; it contains no credentials or request/response bodies. The test is opt-in; an
ordinary Go test run skips it. If the private DB/admin precondition is absent, it skips rather
than falling back to the durable demo.

Current O2 state: the final-source private disposable five-flow functional smoke passed.
The [I10-02 report](../delegation/I10-02-disposable-five-flow-smoke-report.md) records
15/15 checks, zero unexpected responses, cleanup failures or reconciliation failures, and
the bounded recovery of one login `429`. The opt-in Go test and Node model tests passed.
This establishes functional smoke evidence only. Full dataset, session, telemetry, latency
and capacity acceptance remain open; it is not a performance or capacity result.

## Manual disposable-target preparation

For a separately designated disposable loopback demo API only, the operator must explicitly
set the disposal marker before preparation. The preparer refuses to make a network request
without `KAPSORA_LOAD_DISPOSABLE=1`. It records `environment.kind=disposable`; the mutating
smoke runner rejects `local` fixtures. Do not point these variables at bioindex.net or a
durable demo API:

```powershell
pnpm load:install
$env:KAPSORA_LOAD_BASE_URL = 'http://127.0.0.1:<disposable-api-port>'
$env:KAPSORA_LOAD_PASSWORD = '<local synthetic demo password>'
$env:KAPSORA_LOAD_DISPOSABLE = '1'
pnpm load:prepare
pnpm load:smoke
Remove-Item Env:KAPSORA_LOAD_BASE_URL, Env:KAPSORA_LOAD_PASSWORD, Env:KAPSORA_LOAD_DISPOSABLE
```

Only use this mode after the target owner has designated and confirmed the disposable
database/server and cleanup boundary. The variables do not make a durable target disposable.

The installer pins k6 **2.2.0**, verifies the official archive's SHA-256 and extracts it
under ignored `tools/k6`; Windows/Linux amd64 are supported. It adds no application
dependency. `KAPSORA_K6_BIN` can point to an existing binary of that exact version.

The preparer accepts only a loopback origin marked disposable and the seeded `DEMO_A` tenant.
It discovers the configured demo hospital/sponsor, physiotherapy entitlement and a priced
hotel room for one night, fourteen days ahead. It writes only synthetic account names and
resource ids to ignored `test-results/load/fixture.json`; passwords and sessions stay in
memory. If inventory, eligibility or seed data is unsuitable, preparation stops with a clear
error. The private integration test supplies its own temporary fixture path and API URL.

## Smoke workflows

The default `pnpm load:smoke` selects all five workflows. Each runs once with one virtual
user, staggered by three seconds, against the real API on the explicitly designated
disposable/dedicated-load target:

| Workflow | Action measured | Completion and cleanup |
| --- | --- | --- |
| read | Organization collection GET | A collection is returned |
| write | Create a service-request draft | Cancel with the response ETag; verify CANCELLED |
| eligibility | Check the configured person/service | A positive result and stored evaluation id |
| hold | Reserve one room/night | Release; verify CANCELLED and restore room/entitlement snapshot |
| import | Stage a small CSV_V1 file | Wait for validation, reconcile valid row count, cancel with a fresh ETag |

Import measures **staging and validation**, not apply or a customer HR/policy adapter.
It requires `import.execute` and a password step-up. PROGRAM_MANAGER now supplies that
permission; demo `admin.a` holds this role in addition to TENANT_ADMIN. Apply migration
000049 for existing system roles, or provision new tenants with the updated template.
The harness itself never changes grants. A PostgreSQL-backed HTTP integration test also
covers applying a staged member and worker redelivery; this is separate from k6 staging.

For a deliberately reduced four-workflow smoke on a separately designated disposable target:

```powershell
$env:KAPSORA_LOAD_WORKLOADS = 'read,write,eligibility,hold'
pnpm load:smoke
Remove-Item Env:KAPSORA_LOAD_WORKLOADS
```

The report then says `partial_functional_smoke` and lists `import` as omitted. An omitted
workflow never counts as passed. A four-workflow run does not satisfy the five-flow evidence
gap; never use a durable or hosted demo to run it.
All configured accounts use the test password supplied in `KAPSORA_LOAD_PASSWORD`.

Setup logs in each distinct account context, checks its required grants and records the
baseline before workload mutations start. Cookies, CSRF, app context and idempotency keys
are real. Password step-up is renewed before expiry, rather than omitted for benchmarking.
Cleanup failure stops load generation. Teardown compares server balances without floating
point arithmetic and ignores object-key order and harmless decimal scale differences.

## Designated load environment

### Internal aggregate telemetry

Set `KAPSORA_TELEMETRY_ENABLED=1` on the panel process for a designated test run.
The existing structured logger emits aggregate records every 10 seconds and database
samples every 30 seconds. No metrics route, extra listener or arbitrary production
output file is created. HTTP labels are a fixed operation/status set; they contain no
URL, ID, query, body, cookie or tenant. Duration buckets are in milliseconds. Pool
gauges and cumulative wait counters come from `pgxpool.Stat`; calculate interval wait
changes from consecutive records. Queue reads have a 1.5-second deadline, sample no
more than 1001 rows per queue, and mark capped counts as lower bounds. A failed query,
tenant limit or absent pool is `available=false`, never a measured zero. Scanner counts
include completed uploads in `SCANNING` or `FAILED` and use tenant-bound transactions
because document rows have forced tenant RLS. Outbox age is omitted for capped samples.
The notification interval records event-to-message-row materialization lag for all
notifications and includes repeated delivery observations. No persisted critical
classification exists, so the **critical-only enqueue SLO remains open**; this signal
does not assert it. The application telemetry collector does not sample database lock
waits or machine CPU/memory. A separate, opt-in, local-only diagnostic samples those
signals on a private dbtest target; it is not application telemetry or capacity evidence.
See the [local observation report](../delegation/local-lock-resource-observation-20261112.md)
for its limits and observed local receipts. An internal test can use the private JSONL sink in
`internal/platform/telemetry`, but the runtime logs only through its normal logger.
The opt-in private five-flow Go test enables this collector and writes a sanitized
server-recorded aggregate to ignored `test-results/load/telemetry-smoke-<db>.json`.

### Dedicated-target read-only preflight

Before `pnpm load:run`, prepare a synthetic `dedicated-load` fixture with at least
5,200 distinct account contexts for the member/staff session model. Place a target
resource inventory JSON under ignored `test-results/load/`, for example:

```json
{"cpuCores":8,"memoryMiB":32768,"storageGiB":250,"source":"operator-host-inventory","observedAt":"2026-11-11T10:00:00Z"}
```

Then set the exact fixture environment name in `KAPSORA_LOAD_TARGET_NAME`, the resource
file in `KAPSORA_LOAD_RESOURCE_MANIFEST`, and the designated database URL in
`KAPSORA_LOAD_DATABASE_URL`. Run `pnpm load:preflight` with `psql` available (or set
`KAPSORA_PSQL_BIN`). The URL stays in the process environment, never the command line
or receipt. The process uses a read-only transaction default and a 60-second SQL
timeout. The aggregate receipt at `test-results/load/preflight.json` records actual
database counts, size and settings plus the operator resource inventory. It contains
no account identifiers or credentials. It does not provision data or sessions. Full
load refuses a stale receipt, a mismatched fixture or counts below 1 million active
persons, 10 million counted historical records, 5,000 active member sessions, 200
active staff sessions and 5,200 distinct fixture accounts. Historical records are
explicitly the sum of service requests, workflow status events, claims, bookings and
invoices; assess whether this is the intended acceptance definition before asserting
the 10 million target. A five-flow `pnpm load:smoke` on a designated disposable target
remains the bounded rehearsal. Neither has run on a dedicated capacity target here.

For a **small synthetic import apply rehearsal**, use the same private disposable Go
test with `KAPSORA_RUN_LOAD_APPLY_TEST=1` alongside `KAPSORA_RUN_LOAD_SMOKE_TEST=1`.
It stages no more than five rows, waits for validation, applies, polls to `APPLIED`,
and checks exact created/updated/skipped counts. The private database is dropped by
the test. A manual `load:smoke` can do the same only with
`KAPSORA_LOAD_IMPORT_APPLY_REHEARSAL=1`, all five workflows, no more than five rows per
import case, and `KAPSORA_LOAD_TARGET_NAME` matching its designated disposable or
dedicated fixture. Applied synthetic records remain in a manual target. This is a
bounded apply check, not 100,000 rows/day or a customer HR/policy adapter. On
2026-11-11 the isolated PostgreSQL rehearsal passed all five workflows and 16/16
k6 checks, with zero reconciliation/cleanup failures. The Go harness passed in
33.607 seconds and emitted sanitized server telemetry; see
[the bounded verification report](../delegation/project-telemetry-verification-20261111.md).

The full 5,200-account session model is **not yet executable by this k6 setup**:
it logs accounts in sequentially, sleeps one second after each login, and setup has
a 30-minute timeout. The API's anonymous login limiter admits 10 requests per minute
with a burst of five per real client IP, so 5,200 logins from one runner source need
at least about 8 hours 40 minutes before request overhead, beyond both setup and the
30-minute idle session lifetime. Before login, the runner rejects a fixture when its
own mandatory pacing alone consumes the entire setup budget (1,800 or more contexts
with the current settings). Pacing and timeout share model constants; the guard does
not copy the target's authentication policy. Passing this necessary check does not
prove feasibility under rate limits, request overhead or session expiry. Three-account
smoke fixtures continue to run normally. A real distributed generator and session topology,
plus a separate measured run, remain required. The read-only preflight gate is
deliberately strict; a passing census alone is not capacity acceptance.

`pnpm load:run` refuses a fixture whose environment kind is not `dedicated-load` and refuses
to omit a workflow. Name the test target, hardware/resources, dataset size, account pools
and workload mix before execution. Full-load execution has not been authorized for the
current local environment and has not been performed.

The fixture's `profile` uses the shape of
[`tests/load/profile.example.json`](../../tests/load/profile.example.json). Each rate means
**workflows per second**, not HTTP requests: draft cleanup, hold release and import polling
add requests. The example is a starting mix, not a validated capacity profile. Each scenario
ramps for two minutes, then holds its rate for ten minutes. `maxVUs` bounds allocation;
dropped iterations fail the run instead of silently shrinking the requested workload.

Only requests started during the ten-minute measurement window count toward the 300 RPS
target (180,000 measured API calls). Successful primary-operation latency thresholds are
read p95 <300 ms, draft write <700 ms, eligibility <1.5 s and hold <1 s. Expected hold
contention refusals are counted separately; the ordinary profile also requires >95% hold
success. Refusals are not fast successful samples. Unexpected HTTP responses, failed
business assertions, incomplete workflows, cleanup or reconciliation failures fail the run.

Use enough **distinct seeded cases and accounts** for the intended contention model. One
member repeatedly trying to hold the same room is not evidence of 5,000 member sessions.
The report states the actual number of authenticated account contexts. It never declares
full-capacity acceptance, even when its thresholds pass.

## Evidence

Aggregate JSON goes to `test-results/load/<mode>-summary.json` by default. An alternative
`KAPSORA_LOAD_OUTPUT` must remain a JSON file beneath `test-results/load`. The runner removes
the previous artifact before a new run and stamps the result with the process exit code.
It records mode, included/omitted workflows, scenario configuration, account/case counts,
revision, dirty-tree state and hashes of the exact workload/fixture inputs. The artifact
contains aggregate timings/counts and fixed operation names; no request/response bodies,
headers, cookies, personal records or resource URLs. HTTP debug/raw external outputs and
environment overrides of the workload schedule are refused by the runner.

Keep raw evidence ignored. Put a concise conclusion and commands in the work-package/PR
report. A one-iteration smoke proves wiring and cleanup; its p95 is not performance evidence.

To close WP-I10-02, still provide:

- Full import staging smoke with the authorized role, and apply/adapter workload once I10-01
  supplies its source contract; measure the 100,000-row/day requirement explicitly.
- Verified 1,000,000-beneficiary /10,000,000-history data and the 5,000 member /200 staff
  session model, actual target sizing and a completed measured load run.
- Pool/lock/resource evidence, scan backlog, notification enqueue and outbox-age observations;
  the HTTP client does not prove those server-side SLOs.
- Baseline, measured bottlenecks, targeted corrections and final reconciliation/results.

## Sources

Targets come from the [frozen baseline](../baseline-v1.2/KAPSORA_Teknik_Proje_Dokumani_v1.2.md)
§§30.4 and 32.1. The runner follows the official k6 guidance for
[arrival-rate workloads](https://grafana.com/docs/k6/latest/using-k6/scenarios/concepts/arrival-rate-vu-allocation/),
[response classification](https://grafana.com/docs/k6/latest/javascript-api/k6-http/set-response-callback/)
and [aggregate summaries](https://grafana.com/docs/k6/latest/results-output/end-of-test/custom-summary/).
