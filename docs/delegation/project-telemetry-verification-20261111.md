# Bounded telemetry and import-apply verification — 2026-11-11

This records local implementation evidence, not capacity or hosted acceptance.
The application can emit opt-in aggregate HTTP durations, pool statistics, bounded
outbox/scan backlog and notification-materialization observations through its
existing structured logger. No additional network listener is introduced.

## Executed checks

All native tests used the explicitly selected isolated PostgreSQL instance on
`127.0.0.1:56432`. The test harness creates and removes its own databases. Neither
the durable development database nor bioindex.net was used for this rehearsal.

- `go test ./internal/platform/telemetry -count=1 -v`: six tests passed, zero skips,
  in 8.320 seconds. This includes real app-role/RLS queue sampling, response-writer
  compatibility, informational/final HTTP status, aborted handlers and bounded
  labels without request data. Receipt:
  `tmp/full-acceptance-20261110/project-telemetry-native.log` and `.exit`.
- `TestDisposableFiveFlowLoadSmoke` with both smoke and import-apply opt-ins:
  passed in 33.607 seconds. Read, write, eligibility, hold and import workflows
  all completed; 16/16 k6 checks passed with zero cleanup/reconciliation failures.
  Import validation and application reconcile exact created/updated/skipped
  totals. Receipt:
  `tmp/full-acceptance-20261110/project-import-apply-rehearsal.log` and `.exit`.
- The rehearsal emitted aggregate client and server receipts:
  `test-results/load/disposable-smoke-kapsora_test_9ca1545b.json` and
  `test-results/load/telemetry-smoke-kapsora_test_9ca1545b.json`. Server aggregates
  include startup polling before API initialization; those 503s are not load-phase
  failures. This is a three-session functional rehearsal, not a peak-load run.
- Root's final Node model/preflight campaign passed 22/22 tests after adding the
  pre-login pacing-budget guard. Pinned lint passed for telemetry, configuration,
  server and worker packages after two lint corrections. Receipts:
  `tmp/full-acceptance-20261110/project-telemetry-lint-r2.log` and `.exit`.
  These are separate checks, not additional native test cases.

## Remaining boundaries

Dedicated-target dataset/session provisioning and measured capacity acceptance
remain open. The current sequential 5,200-account setup exceeds its time budget;
the load preflight intentionally refuses insufficient datasets or session counts.
There is no 300-RPS, 100,000-import-rows/day or 1-million-person acceptance claim.

Notification lag measures all materialization attempts, including retries; it
does not prove a critical-only notification SLO. Lock-wait and host CPU/memory
measurement remain outside this collector. Live storage/scanner readiness was
not asserted by the disposable demonstration. No new package has been deployed
on the strength of these checks alone.
