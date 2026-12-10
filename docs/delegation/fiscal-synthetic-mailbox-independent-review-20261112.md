# Synthetic mailbox Checkpoint A independent review — 2026-11-12

## Scope and result

Reviewed migration `000090`, `internal/fiscal/gateway`, `internal/fiscal/mock`, and mailbox application code. This remains an internal, unwired synthetic adapter. No API, runtime activation, customer source, fiscal validity, or financial transition was assessed.

The original implementation had two reproduced defects: enrollment could commit after the document digest changed between byte read and its locked transaction, and a failed run with a durable first entry could replay its receipt after that source became inaccessible. The first regression was reproduced with a source that models the actual separation between `OpenBytes` digest checking and `FiscalSourceAllowedTx` disclosure checking. Both native subtests failed before repair and pass after repair.

The repair rechecks document digest and byte size in the locked enrollment/import transaction. Failed or interrupted run replay now checks the mailbox's visible sources. Read paths require an active provider. Migration `000090` now guards immutable mailbox and entry identity fields while allowing state transitions, and its event constraint admits the planned enable/disable actions. The down migration removes both guard functions.

## Verification

With Go 1.27.4 and isolated PostgreSQL 18 at `127.0.0.1:56432`:

`go test ./internal/fiscal/application -run 'TestReviewSyntheticMailboxDigestDriftAndFailedReplay|TestSyntheticMailboxMigrationRoundTrip' -count=1 -v` passed in 10.043 seconds. The five review subtests cover enrollment digest drift, persisted provenance guards, failed partial-run replay after source revocation, poll digest drift, and inactive-provider detail/history denial. Migration down/up round trip passed. `go test ./internal/fiscal/mock ./internal/fiscal/gateway -count=1` passed; the gateway has no tests of its own. Application compilation passed with `go test ./internal/fiscal/application -run '^$' -count=1`.

The existing Checkpoint A suite separately covers bounded multi-page import, duplicate and altered-hash conflict, transient retry/backoff, lease recovery, source denial, concurrent poll rejection, and unchanged financial table counts. This review did not repeat its full native run after the fixes.

## Remaining boundary

Checkpoint B still needs HTTP route, current-grant stored-receipt gate, CSRF/idempotency, scoped list and enable mutations, disabled-runtime proof, and API tests. No live provider transport, signature/rules validation, or customer acceptance is established. Document source integrity is checked when bytes are read and against the current database digest before persistence; stored provenance does not promise perpetual storage integrity.
