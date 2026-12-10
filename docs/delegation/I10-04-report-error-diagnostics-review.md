# C2 report error diagnostics review — 10 November 2026

Status: **Independent bounded source review passed.** This covers the C2 diagnostic changes only; it is not a full report-module privacy certification or hosted verification.

## Baseline and delta

I compared the four changed production files against `dist/celikpanel/20261110-review-desk-rc3/source.zip`. The actual C2 delta replaces raw error logging in `internal/report/transport/http/handler.go` and `internal/report/application/{export,expiry,reconcile}.go`. The two redaction test files are new relative to that snapshot. Preexisting report authority changes were not attributed to C2.

## Findings

- The HTTP fallback logs the fixed operation, the request ID supplied by the UUID-validating request middleware, and the Go error type. It still responds with the existing 500 `INTERNAL_ERROR` problem, without driver text. The recognized application and validation branches remain ordered and mapped as before.
- Export render failure logs the fixed operation, tenant/export UUIDs, constrained export kind, and Go error type. It still calls `failExport` with `failureCodeFor(err)`. The separate transaction persists the existing stable failure code and `report.export.failed` audit event; the worker's handled failure return remains unchanged.
- Scheduled expiry and reconciliation failures log the fixed operation, tenant UUID, reconciliation day where applicable, and Go error type. Their per-tenant continue-and-count behavior and returned sweep result are unchanged by C2.
- The tests put an ASCII marker in both `PgError.Message` and `Detail` and assert that `err.Error()` contains it, proving the old raw-error log would have exposed it. The HTTP test checks 500/code plus bounded fields. The export application test checks redaction, persisted `RENDER_FAILED`, and one failure audit event. The scheduled test checks both operation logs without the marker.

The parent reports the three focused native tests, vet, and pinned lint passed. I did not run database tests during C4's native campaign. This review establishes the inspected C2 paths and synthetic-marker controls, not every possible report dependency failure or downstream log sink.

## Later report regression and fixture correction

Root's subsequent full native report run initially failed `TestEveryDownloadIsCountedAndAudited` at the first download with `identity: permission denied`. The retained failed-run evidence is [`continuation-report-native.jsonl`](../../tmp/bioindex-deployment/continuation-report-native.jsonl) and its [`exit` marker](../../tmp/bioindex-deployment/continuation-report-native.exit). The report service's export grant check passed; its document gateway then rejected the fixture's zero-value `RequestContext.App`. Current document download authority requires a backoffice or provider app for this non-member export read.

The correction changes only `internal/report/application/fixture_test.go`: `readerRC` and `plainExporterRC` now use `identity.AppBackoffice`, and the provider-scoped context uses `identity.AppProvider`. No production authority, export code, or document gate was loosened. Three targeted export download, expired-download, and queued-download tests then passed in **9.725s**. A fresh full native `go test -p 1 ./internal/report/application ./internal/report/transport/http -count=1` passed both packages (**94.658s** and **0.203s**). Focused `go vet` and `git diff --check` passed; repository-pinned lint reported **0 issues**. These passing results were observed in the agent tool output; no separate passing JSON receipt was saved. Independent `overnight_review_sol` review accepted the exact three fixture app assignments against the RC3 source and confirmed production authority was unchanged.
