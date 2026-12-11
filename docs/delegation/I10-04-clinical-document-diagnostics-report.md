# I10-04 clinical and document diagnostics: bounded O7 result

Date: 2026-11-10. Status: **independent review and native verification passed**. This is the O7 source-to-sink slice in `docs/plan/overnight-roadmap-20261110.md`, not a complete log, audit, identifier or clinical privacy certification.

## Confirmed sinks and correction

| Source path | Synthetic boundary check | Result |
| --- | --- | --- |
| `internal/health/transport/http/handler.go` unexpected fallback | Wrapped `pgconn.PgError.Detail` carrying a clinical-note marker passed to the actual `writeError` handler | Log omits marker; response remains 500 `INTERNAL_ERROR`; fixed operation, request ID and Go error type remain. |
| `internal/claim/transport/http/handler.go` unexpected fallback | Wrapped `pgconn.PgError.Detail` carrying a diagnosis marker passed to `writeError` | Same bounded diagnostics and unchanged generic 500 mapping. |
| `internal/document/transport/http/handler.go` unexpected and storage-unavailable branches | Wrapped database filename marker, and `ErrStoreUnavailable` wrapped with a signed-URL-like token | Neither marker reaches log or response. Generic failure remains 500 `INTERNAL_ERROR`; storage failure remains retryable 503 `DOCUMENT_STORE_UNAVAILABLE`. |
| `internal/health/application/service.go::recordDenial` | Failed separate denied-access audit transaction with a synthetic access reason and wrapped database detail | The denied `AccessEvent` still reaches the recorder with its intended reason. Only the failed diagnostic copy is redacted; log keeps operation, request ID and error type. |
| `internal/claim/application/service.go::recordDenial` | Same failed denied-access audit boundary for a claim | Same denied audit attempt and redacted diagnostic behavior. |

These changes do not alter mapped 403/404/428 refusals, transaction placement, application grants, stored authorized access reasons, or business state. Only free-text wrapped error logging was changed. Adjacent tests are `error_redaction_test.go` in the three HTTP packages and `denial_error_redaction_test.go` in the two application packages.

## Verification actually run

- Focused `go test -p 1` over the five affected packages passed the HTTP synthetic tests. In the initial process without a test database URL, both application integration tests skipped; that pass alone was not treated as native verification.
- After the repository's `Import-DotEnv`, `go test -p 1 ./internal/health/application ./internal/claim/application -run '^TestDenied(Health|Claim)AuditFailureOmitsReasonFromDiagnostics$' -count=1 -v` passed both disposable PostgreSQL tests, 3.58 s and 3.41 s, with no skips.
- `go vet` for all five packages and `git diff --check` for the ten owned files passed. The production and test files were formatted with `gofmt`.
- Independent `load_evidence_sol` review passed the five assigned sinks. The three HTTP synthetic tests call the production `writeError` mapper directly; they do not exercise the full HTTP router.
- Root's full native five-package run passed **166 top-level / 246 including subtests**, with zero failures and zero skips. The retained summary is [`clinical-document-native-summary.json`](../../tmp/overnight-20261110/clinical-document-native-summary.json). Package durations were health HTTP 119.241s, claim HTTP 0.269s, document HTTP 19.860s, health application 176.817s and claim application 253.603s.
- Root's six-package lint campaign reported zero issues after minor cleanup. The post-lint app-server/document-HTTP native rerun separately passed **12 top-level / 14 including subtests**, with zero failures and one intentional opt-in load-smoke skip; see [`panel-document-postlint-summary.json`](../../tmp/overnight-20261110/panel-document-postlint-summary.json). It is a separate checkpoint and is not added to the 166/246 total because document HTTP overlaps. O1/O6/O7 changes are local source evidence and are not present in the currently active hosted RC2.

## Scope limit

The same raw fallback pattern exists in `internal/report/transport/http/handler.go`; O7's optional sixth-file extension was not started. Other module error sinks, historical logs, hosted deployment of this change, and an external penetration test are outside this result. The existing broader [operational disclosure report](I10-04-operational-disclosure-report.md) tracks other reviewed and remaining sinks.
