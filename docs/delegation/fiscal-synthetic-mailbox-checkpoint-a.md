# Synthetic fiscal mailbox checkpoint A

Date: 2026-11-12. Scope: internal backend only; no route, runtime activation, or customer UI.

## Delivered

- Migration `000090` adds `fiscal.mock.manage`, tenant-scoped mailbox, entry, run, and append-only event tables with RLS, composite tenant FKs, and restricted app grants. The permission is not assigned to existing roles.
- `internal/fiscal/gateway` defines a narrow fetch/status port. `internal/fiscal/mock` supplies a local, versioned fixture catalog and a DB-backed, signed-continuation adapter without a network client.
- `MailboxService` enrolls only catalog XML already held by a CLEAN provider-owned document; polls bounded pages; records retry/backoff and lease recovery; commits review import and entry checkpoint in one transaction. Review items remain `PARSED_UNVERIFIED`. Duplicate ETTN/hash links to the original authorized review item; altered hash records a conflict.
- Mailbox detail/history and run replay refresh grants and source disclosure. Transport continuations, lease token, and request key are excluded from JSON projection.

## Verification

- Native PostgreSQL 18 at `127.0.0.1:56432`, Go 1.27.4: `go test ./internal/fiscal/application ./internal/fiscal/mock ./internal/fiscal/gateway -count=1` passed. Application package completed in 64.440 s.
- `TestSyntheticMailboxDurablePollAndConflict` covers a five-envelope, three-page sequence, exact enrollment replay, unavailable transport and persisted backoff, source denial without cursor advance, three imports plus duplicate and altered-hash conflict, read/replay denial after source loss, concurrent poll rejection, expired lease recovery, and unchanged invoice, invoice-claim, claim, and payment row counts (all zero in its isolated fixture).
- `TestMailboxTransportStateIsPrivate` passed. `TestSyntheticMailboxMigrationRoundTrip` applied 000090 through the migration harness, then executed its down and up SQL in an isolated database; passed in 5.26 s.

## Boundary and remaining work

This proves the internal stateful simulator against an isolated database and synthetic bytes. It does not prove actual upload/scan behavior, HTTP middleware, stored-result replay, UI, or runtime feature gating. The mailbox is not wired into `main.go`. A scoped list and enabled-state mutation are not exposed or implemented in checkpoint A and need concrete API decisions before checkpoint B. No live integrator, legal validation verdict, accounting integration, or automatic invoice matching is claimed.

## Independent review receipt

The [independent review](fiscal-synthetic-mailbox-independent-review-20261112.md) reproduced two gaps before repair: a document digest could change between byte read and enrollment without preventing commit, and a failed partially committed run could replay after its source became inaccessible. The repaired application rechecks digest and byte size in the locked transaction and rechecks sources on failed/interrupted replay. It also denies detail/history for inactive providers. Migration `000090` now guards immutable mailbox/entry identity fields and its down migration removes those guards.

On PostgreSQL 18, the five added native review subtests and the `000090` down/up round trip passed together in 10.043 seconds with Go 1.27.4. This receipt covers the internal Checkpoint A state and does not claim API or runtime acceptance.
