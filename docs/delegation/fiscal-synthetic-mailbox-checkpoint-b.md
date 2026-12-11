# Synthetic fiscal mailbox checkpoint B

Date: 2026-11-12. Scope: demo-gated API and authenticated local runtime; no live fiscal transport.

## Delivered

- OpenAPI `FiscalMock*` contract for capability, fixture download, scoped mailbox list/create/detail, enable/disable, enrollment, poll/retry, and paginated history. Root generated Go and TypeScript clients from this contract.
- `MailboxHandler` uses explicit camelCase DTOs. It excludes transport continuation, lease token, and request key; responses use `Cache-Control: no-store`. Fixture bytes come only from the checked-in, exact-hash catalog with `nosniff` and attachment headers.
- The runtime wires the handler through existing CSRF and idempotency middleware when the demo flag is on. Stored create/enroll/poll receipt gates refresh grants and source disclosure. No production route mutation is enabled without demo mode and `fiscal.mock.manage`.
- Service additions include a disclosure-filtered signed-cursor mailbox list, current-provider checks, and ETag-based enable/disable. Enrollment and poll finalization compare currently stored scan digest and byte size against the actual parsed bytes under the document graph lock. Failed-run replay rechecks registered source visibility.

## Verification

- `go test ./internal/app/api -run TestFiscalMockAuthenticatedMailbox -count=1 -v` passed against isolated PostgreSQL 18 (4.994 s). The test uses the real router, normal document upload/complete/scan, pinned fixture download, four fixture enrollments, two polling pages, duplicate/conflict outcomes, history pagination, saved create/poll receipt replay, current source and grant revocation, disabled demo route, and zero invoice/claim/payment rows.
- `go test ./internal/fiscal/application ./internal/fiscal/transport/http -run 'TestSyntheticMailboxDurablePollAndConflict|TestReviewSyntheticMailboxDigestDriftAndFailedReplay|TestMock' -count=1 -v` passed. The independent regressions include digest drift, failed partial-run replay after source loss, inactive-provider read, and persisted provenance immutability. The migration 000090 down/up round trip passed.

## Limits

The API test grants `fiscal.mock.manage` to a disposable tenant-scoped backoffice role. Current identity routing treats `ORGANIZATION` grants as provider-app grants, so a provider-scoped backoffice mock grant is not accepted by the existing app lens. The [Astra decision](../plan/fiscal-demo-authority-decision-20261112.md) now explicitly retains app isolation and uses narrowly permissioned TENANT demo roles; it does not claim provider-scoped staff delegation. A subsequent root HTTP extension covers missing CSRF, absent/stale If-Match, disable/enable and refusal to poll a disabled mailbox: `project-mailbox-http-controls-r2.log/.exit`, PASS 6.084 s. The first test expected 404 for disabled polling; the actual authorized service uses 403, and the corrected expectation passed. HTTP transport backoff/retry remains separate from the application-level proof. Fixture upload remains an operator action through the existing document workflow. No live transport, fiscal acceptance, legal verdict, accounting action, or automatic association is claimed.
