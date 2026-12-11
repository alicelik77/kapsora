# Synthetic fiscal response R1 backend receipt

Date: 2026-11-12. Scope: internal synthetic response backend and migration 000092. This is not live fiscal response acceptance.

## Implemented

- Two dedicated permission codes, `fiscal.mock.response.prepare` and `.approve`, without automatic customer-role grants. Demo tenant role provisioning is a separate one-time extension.
- One response aggregate per tenant and fiscal inbox, pinned to a successfully imported catalogued `TICARIFATURA` synthetic envelope. Ordinary uploads and basic-profile entries cannot create a response. Source hash, ETTN, fixture provenance and current source disclosure are rechecked.
- Draft editing, submit, checker return, cancellation, and approval with row versions. Creator, submitter and all content editors are excluded from approval. The approved versioned simulator payload and stable delivery key are immutable. Approval and one identity-only outbox event commit together.
- Synthetic adapter receipt persistence uses the same graph-locked, freshly authorized database transaction as a new send. Its key and payload hash bind to the approved aggregate. Post-commit lost acknowledgement is reconciled by key after restart without another send. An existing receipt can be recorded even when runtime or current grants later block new sends; callers still need current access to read it.
- Append-only response/editor/receipt/event provenance, receipt freeze trigger, bounded delivery attempts/backoff and safe error codes. Historical approved/acknowledged response reads survive mailbox disable when the source and current reader grants remain valid; disabled runtime and mailbox prevent new sends.

## Native evidence

- `go test ./internal/fiscal/application -run 'TestSyntheticResponse' -count=1 -v` passed on isolated PostgreSQL 18, Go 1.27.4 (10.825 s after review fixes).
- `TestSyntheticResponseMakerCheckerLostAcknowledgement` exercises commercial fixture enrollment/poll, duplicate aggregate denial, returned and edited revision, stale/maker approval denial, source loss at approval, one outbox event, approved-payload and editor DB guards, disabled mailbox send refusal with historical read, revoked checker send refusal, provider/document graph locks held during transactional send, key/hash conflict, lost acknowledgement, process-restart reconciliation, immutable acknowledged receipt, basic-profile refusal and zero invoice/claim/payment rows.
- `TestSyntheticResponseMigrationRoundTrip` executed 000092 down/up in a disposable database; passed. The independent reviewer's `TestMockResponseSnapshotDatabaseOutageIsRetryable` also passed (7.3 s), showing a transient snapshot DB outage is not misclassified as a permanent outbox failure.
- The 2026-11-12 follow-up run `go test ./internal/fiscal/application -run 'TestSynthetic(SLA|Response)' -count=1` passed (16.953 s). A transient worker-authority store failure is retryable; an expired retry then detects a revoked checker before creating any receipt.

## Boundaries

The response service and handler are not a live transport or UBL ApplicationResponse. They do not change review-inbox trust (`PARSED_UNVERIFIED`), invoice approval, claim, allocation or payment. Worker runtime needs the narrow current-actor authority implementation that locks active actor, membership, grants and role permissions in the same transaction; graph lock alone does not serialize IAM revocation. R2 router/worker integration, authenticated HTTP acceptance, customer UI and independent closeout remain separate gates.
