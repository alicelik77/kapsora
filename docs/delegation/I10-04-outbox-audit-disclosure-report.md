# I10-04 outbox and audit disclosure: bounded local continuation

Date: 2026-11-10. Status: **O6 bounded fixes and focused PostgreSQL review complete, per owner receipts; broader I10-04 operational disclosure review remains open.** This report covers only ordinary outbox failure diagnostics and the identity PostgreSQL audit sink identified in [the overnight plan](../plan/overnight-roadmap-20261110.md#o6--remaining-ordinary-operational-error-sinks-next-sol-after-o1-review). It does not close the full WP-I10-04 review.

## Findings and changes

Before this slice, ordinary handler failures were copied from `err.Error()` into `system.outbox_event.last_error_message` (up to 500 bytes); poll and mark/defer failures also logged raw database errors. The identity audit sink logged raw database errors on transaction begin, record write and commit. Driver details can contain submitted identifiers, SQL values or connection information.

| Boundary | Current safe diagnostic | Behavior preserved |
| --- | --- | --- |
| Outbox ordinary handler failure | Persist fixed `handler failed (<KIND>)`; log event identity and fixed classification, not handler text. | `TRANSIENT`, `PERMANENT` and `SECURITY` kinds/codes remain. Ordinary transient errors retry with existing backoff and dead-letter after the configured attempt limit. Permanent/security errors retain their existing immediate terminal behavior. |
| Critical document scan delivery | `RetryUntilSuccess` is configured for the document scan request event; no raw handler detail is persisted. | Transient scanner failures continue retrying beyond the ordinary `MaxAttempts` limit. Permanent/security failures still dead-letter; a bounded integer-attempt guard remains to prevent overflow. |
| Outbox polling and database mark/defer failures | Log the fixed operation and Go error type; omit wrapped database text. | `RunOnce` still returns a poll error; the background loop logs it and retries on a later poll. Mark/defer behavior and event state transitions are unchanged. |
| Identity audit persistence | For begin/write/commit failures, log operation, action code and Go error type only. | The sink still returns the original error to its caller. Begin → record → commit order and transaction behavior are unchanged. |

Outbox handler and fanout panics retain fixed permanent errors without panic payloads. Fanout still invokes later handlers after one panics, and the event retains its permanent classification. Existing outbox rows are not rewritten; there is no schema migration or historical-data scrub.

## Regression coverage and recorded verification

The owner reports the focused native PostgreSQL cases and both target packages passed serially with a local PostgreSQL test administrator and disposable `dbtest` databases:

```text
go test ./internal/platform/outbox ./internal/identity/infrastructure/postgres -count=1 -p=1 -parallel=1 -timeout=20m
```

Owner-reported package durations were 22.435s and 13.535s respectively. Scoped `go vet` and `git diff --check` also passed. Independent `load_evidence_sol` review reported no findings. These are owner/reviewer results; this documentation pass did not rerun the commands.

The exercised cases include a synthetic driver-detail marker in transient failure text with the exact safe persisted summary, retry to normal dead-letter at the configured limit, scan-style retry beyond that ordinary limit then success, direct and fanout panic payload suppression with continued fanout, and identity audit write-failure propagation without logging the wrapped marker. Audit logging's begin/write/commit safe format is also checked at the helper boundary. The write failure uses the real sink with a failing recorder; begin and commit failure cases are not represented as injected end-to-end transaction failures.

The preceding O1 six-package run is recorded separately in [the prior report](I10-04-operational-disclosure-report.md). Its 62 top-level / 1,058 including-subtest results and Mailpit skip are not combined with or recast as O6 results.

## Limits

This checkpoint addresses the two assigned ordinary-error sinks and the critical document-scan retry contract. The audit sink deliberately returns original errors unchanged; callers' separate error logging is outside this slice. It does not establish that every logger, audit sink, adapter, historical error row or encrypted-identifier path is safe. It does not rewrite or delete historical outbox rows, change audit event contents, perform a production data scrub, or prove live scanner delivery. WP-I10-04 and formal customer/institution acceptance remain open beyond this bounded review.
