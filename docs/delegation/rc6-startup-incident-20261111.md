# RC6 startup diagnosis — 2026-11-11

The operator's CelikPanel restart/redeploy reported no listener at 127.0.0.1:30000. Public `/health` returned 502. The supplied startup log identifies the cause before binding:

```text
ERROR panel exited error="KAPSORA_INVITATION_DELIVERY_MODE must be disabled, manual or local-loopback"
```

`RunPanel` validates configuration before calling `Run`, which opens the panel-provided address. This error establishes an invalid effective invitation delivery value; the exact stored value has not been inspected, so whitespace, quoting, or pasting the full assignment are possibilities, not confirmed facts. No port change, SMTP configuration change, database grant or schema reset is indicated.

The exact delivered RC6 binary was rerun on Linux with production settings and `KAPSORA_INVITATION_DELIVERY_MODE=manual`: startup, health, three embedded SPAs and graceful shutdown passed. Evidence: `tmp/full-acceptance-20261110/completion-rc6-manual-startup.log`, `tmp/bioindex-deployment/completion-rc6-manual-linux-smoke.json`.

An authorized read-only database check found schema version 75, dirty=false, with all inspected migration-76 artifacts absent. The failed start did not enter migration 76. No database mutations were made during diagnosis.

The operator correction was applied: the existing `KAPSORA_INVITATION_DELIVERY_MODE` was set to exactly `manual`, then the program was restarted. The earlier request for a correction is historical; the current active-release/readiness result is recorded below.

Separate from the fatal configuration error, an earlier running-process warning reports an unhandled `reimbursement.paid` outbox event. Source review classifies it as an intentionally retained business event for a future reconciler, not a lost member notification or the cause of the startup failure. `RecordReimbursementPayment` commits the PAID state, a separate `notification.requested` for the member, the business `reimbursement.paid` event and audit in one transaction (`internal/billing/application/reimbursement.go`, `internal/billing/application/settlementnotify.go`). The worker handles `notification.requested` but does not register a consumer for this future financial event (`internal/app/worker/worker.go`). The dispatcher leaves unknown events PENDING for an hour and restores the attempt count, explaining a recurring attempt 1 warning (`internal/platform/outbox/dispatcher.go`, `db/queries/system.sql`). The pending count includes all PENDING/FAILED event types, so 13 cannot be attributed to this one event from the warning alone. No event is acknowledged, deleted or assigned a no-op handler; M9's eventual reconciler must consume it idempotently. `TestRecordingTheReimbursementPaymentMarksItPaid` verifies the paid state and safe member notification variables; a future M9 test should separately prove the business-event consumer and replay behavior.

**Status update — 2026-11-11, 00:19:48 Europe/Istanbul (2026-11-10 21:19:48 UTC):** the correction was applied and the live check confirms `20261110-completion-rc6` active, health `ok`, readiness `ready`, all three application asset hashes matching, and `restartRequired: false`. See `tmp/bioindex-deployment/completion-rc6-staging-live-check.json`. This supersedes the earlier pending-activation statement; the upload receipt remains unchanged as historical evidence of the staged state.

The 17-role RC6 read regression has passed. S2 A5 hosted onboarding/password/reimbursement and final read-only audit/ledger checks pass: all three member wallets balance with zero reserves; one invitation accepted, zero open; one member grant, zero foreign grants; create/approve/handoff/accept audit events are safely recorded. See `tmp/completion-20261110/hosted-onboarding-rc6-20261111-a5/readonly-final-audit.json`. S3 found a product defect on active RC6: canonical CONTRACT_PUBLISHER GET of an UNDER_REVIEW version returns 404. Source fix is underway with Sol review; RC7 is required for replay. RC6 remains active and no RC7 pass is claimed; final reconciliation remains. Activation is verified, but the finite completion contract is not yet passed.
