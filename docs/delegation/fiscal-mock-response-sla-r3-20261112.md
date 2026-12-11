# Synthetic fiscal response SLA backend receipt

Date: 2026-11-12. Scope: migration 000093, fiscal application, and workflow integration. This is a synthetic rehearsal policy, not a legal deadline interpretation.

## Implemented

- Catalog receipt determines immutable 192-hour due and 24-hour reminder instants. The first commercial import creates one dedicated `OTHER/FISCAL_MOCK_RESPONSE_V1` work item with an explicit due time; duplicate envelopes do not restart it. Basic invoices create none. Queue SLA remains NULL; the fiscal due port rejects a conflicting queue rather than adopting its policy.
- A mailbox clock begins at the pinned catalog receipt and advances only through an explicit, current-authority, source-bound, monotonic command. The wall clock is reported separately. The simulator clock affects no other module. Replay rechecks current mock manage/import/read rights and all enrolled source documents without comparing the old clock version.
- Reminder and overdue events are recorded once. Exact due blocks new submit, approval, and send; durable preexisting receipt reconciliation still runs. Acknowledgement completes the work item with a synthetic outcome; cancellation cancels it. Generic work-item completion cannot approve or send a fiscal response.
- Worklist list/get/claim/release/reassign/comments/recovery go through current fiscal provider and source disclosure. List filters hidden items and virtual overdue status before its visible page boundary. Generic wall-clock escalation excludes these tasks. Synthetic rows carry `syntheticOverdue` and `clockKind` through the HTTP projection; OpenAPI generation and UI are owned by root.
- `SweepPending` pages tenants' mailboxes by last examined ID, resolves an active human actor and grants within a graph-locked transaction, and skips revoked source/actor work without starving later mailboxes. Root owns scheduler and HTTP wiring.

## Verification

- `go test ./internal/fiscal/application ./internal/workflow/application -run 'TestSyntheticSLA|TestQueuePermissionDecidesWhoSeesAndClaimsTheWork' -count=1 -v` passed on isolated PostgreSQL 18 and Go 1.27.4 (fiscal 8.831 s, workflow 4.332 s).
- `TestSyntheticSLAMigrationRoundTrip` executes 000093 down/up. `TestSyntheticSLAClockWorkItemAndDeadline` checks receipt provenance, exact reminder and deadline, repeat sweep, no wall-clock escalation even at 2030, virtual overdue filtering, source-hidden list/get/claim, generic completion denial, clock rollback and provenance guards, current replay access, and synthetic acknowledgement closure. The focused fiscal response/SLA rerun passed in 16.953 s after worker retry changes.
- Compile checks passed for fiscal, workflow, API, worker, and scheduler packages. Root's integrated HTTP and UI checks remain separate receipts.
- `go vet` passed for fiscal application, workflow application/repository/HTTP, and scheduler packages.
- `go test ./internal/app/scheduler -run '^TestFiscalSLAJobRealIdentityAndSource$' -count=1 -v` passed (4.565 s) with the production scheduler constructor, real identitypg actor authority, and real document disclosure. It checked empty/no-due, document-read revocation, restored grant, exactly one reminder and overdue, and repeat sweep. Tenant/mailbox keyset loops were reviewed; a 101-mailbox runtime fixture was not run.

No invoice, allocation, claim, payment, or fiscal trust status is mutated by this checkpoint.
