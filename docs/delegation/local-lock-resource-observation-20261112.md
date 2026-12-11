# Local lock and resource observation — 12 November 2026

This is a narrow local diagnostic for missing lock visibility and host resource observations. It is **not a load test, capacity acceptance, application telemetry, or hosted evidence**. The receipt explicitly sets `diagnosticOnly: true` and `capacityAccepted: false`.

## What the diagnostic samples

[`scripts/load/observe-local.mjs`](../../scripts/load/observe-local.mjs) runs a bounded `psql` query and samples Node's whole-machine CPU and memory counters. The database aggregate is limited to the current database: sessions other than the diagnostic's own connection that are waiting on a lock, and the subset with blocking session IDs. It first checks for superuser or `pg_read_all_stats` visibility. When visibility is absent, lock counts are `available: false` with `insufficient_stats_visibility`; the script does not report zero.

CPU busy percentage is derived from operating-system counter deltas between samples, and the first sample has no CPU interval. Memory total/free and CPU describe the **whole host**, not this application or database process. These are coarse snapshots; they do not measure sustained utilization, queueing, workload latency, connection-pool pressure, or service-level objectives.

The observation model validates an explicitly named `kapsora_test_<8 lowercase hex>` database and rejects any target other than PostgreSQL at `127.0.0.1:56432` with SSL disabled. The `psql` child environment is rebuilt from a small host-variable allowlist and explicit `PGHOST`, `PGPORT`, `PGDATABASE`, `PGUSER`, `PGPASSWORD`, `PGSSLMODE`, and `PGOPTIONS` values. Inherited `PGHOSTADDR`, service, passfile and libpq option overrides are not passed through. The database URL and expected database name come from environment variables; the URL is not printed or included in the receipt.

The current bounds are 2–20 samples, spaced 100–2,000 ms apart, with no more than 30 seconds between the first and last scheduled sample. Defaults are 8 samples at 500 ms. The query uses a 2-second libpq connect timeout, a 1-second SQL statement timeout and a 750-ms lock timeout. Each `psql` query child has a 2.5-second wall-clock bound and a short reap attempt; an unreaped process stops further sampling. The stdout aggregate is capped at 4,096 characters. Output is validated under `test-results/load/`, written with mode `0600`, and contains aggregate counts, host counters, timestamps, and availability reasons—not credentials or raw SQL.

## Reproduce on a disposable local target

Use credentials from the approved local test configuration and keep the URL in the process environment. Do not paste it into shell history, a command argument, a receipt, or a log. Replace the target name and URL placeholders with the exact same private dbtest name; do not point the script at a hosted, shared, durable demo, or other database.

```powershell
$env:KAPSORA_OBSERVE_DATABASE_URL = 'postgres://<user>:<password>@127.0.0.1:56432/kapsora_test_<8hex>?sslmode=disable'
$env:KAPSORA_OBSERVE_EXPECT_DB = 'kapsora_test_<8hex>'
$env:KAPSORA_OBSERVE_SAMPLES = '4'
$env:KAPSORA_OBSERVE_INTERVAL_MS = '250'
$env:KAPSORA_OBSERVE_OUTPUT = 'test-results/load/local-observation.json'
# Optional if psql is not on PATH:
# $env:KAPSORA_PSQL_BIN = 'C:\path\to\psql.exe'
node scripts/load/observe-local.mjs
```

`KAPSORA_OBSERVE_DATABASE_URL` and `KAPSORA_OBSERVE_EXPECT_DB` are required. `KAPSORA_OBSERVE_SAMPLES` and `KAPSORA_OBSERVE_INTERVAL_MS` select only values within the stated bounds. `KAPSORA_OBSERVE_OUTPUT` defaults to `test-results/load/local-observation.json`; `KAPSORA_PSQL_BIN` defaults to `psql`. The runner exits nonzero if it is interrupted, cannot record the requested samples, or every database sample is unavailable. A partial local diagnostic must not be relabeled as an accepted load run.

## Recorded local observations

On 2026-11-12, two four-sample receipts used 250-ms spacing against the explicitly named private dbtest target. [`local-observation-blocked-visibility.json`](../../test-results/load/local-observation-blocked-visibility.json) recorded four available samples with one lock waiter and one blocked session in each sample. [`local-observation-recovered-visibility.json`](../../test-results/load/local-observation-recovered-visibility.json) recorded zero lock waiters and zero blocked sessions in all four samples. The latter was scoped to its named database while a separate private test database remained in a lock wait; it does not measure or infer activity in that other database.

[`local-observation-noinherit.json`](../../test-results/load/local-observation-noinherit.json) and [`local-observation-bypass.json`](../../test-results/load/local-observation-bypass.json) each requested two samples at 100-ms spacing. Both recorded `insufficient_stats_visibility` for both database samples. This is evidence that the query path reports unavailable counts without treating missing visibility as zero; it is not evidence of no lock waits.

The receipt host counters show approximately 33.7 GB total memory for the machine at that observation and varying free-memory snapshots. CPU counter deltas were available after the first sample. These short snapshots are context only; they do not establish a machine profile, utilization envelope, or capacity.

## Final verification

The bounded local observation packet is complete. The Windows Node suite passed **6/6** (`tmp/full-acceptance-20261110/local-observation-node-final.log`, exit 0). It includes a real stalled helper process stopped by the observer's wall-clock timeout and a helper emitting raw query/credential markers; those markers are absent from the aggregate receipt. These are helper-process bounds, not a claim that a live SQL statement hit its configured timeout.

Root ran the same suite on native Linux Node v26.13.0 through WSL after final formatting: **6/6 passed, zero skipped**, exit 0 (`local-observation-posix-final.log`). That run exercised actual POSIX SIGTERM delivery: the observer wrote an interrupted receipt, stopped before the requested sample count and exited 130 promptly. Windows process termination uses TerminateProcess, so a catchable graceful SIGTERM receipt on Windows is not claimed.

The opt-in native PostgreSQL fixture passed again after cleanup corrections (`local-observation-fixture-cleanup-final.log`, exit 0). It verifies that another private database remains blocked while the selected database recovers. Temporary databases, connections and roles were cleaned up. Root independently confirmed zero `kapsora_observe_*` roles and no temporary observation manifest/release/stop files. The shared PostgreSQL service was left running.

Independent Sol review identified and checked corrections for effective stats privileges (`USAGE`, not membership or BYPASSRLS), inherited libpq endpoint overrides, per-query process cleanup, first-sample CPU availability and partial-setup role cleanup. No remaining reproducible finding was reported within this harness. Prettier and Go formatting checks pass. The access-history application release was already frozen separately; this packet changes development scripts/tests/docs only and needs no application restart.

This closes local diagnostic tooling and its bounded contention rehearsal. Full dataset/session topology, measured capacity, deployed-host observations, pool/load bottleneck evidence and service-level acceptance remain separate work; no claim of full WP-I10-02 completion is made.
