# I10-04: session validity and CSRF verification plan

Date: 2026-10-17. Planning/decomposition: Astra (`gpt-6-astra`). ASSESSMENT ONLY: no tests, service operations or database changes were performed. Previous dependency/secret verification is COMPLETE LOCALLY. This is a separate finite checkpoint within ACTIVE WP-I10-04.

## Exact boundary

Verify that session expiry, revocation and actor suspension prevent protected reads/writes, and missing/invalid/session-mismatched CSRF cannot reach protected mutation effects. Use current middleware and selected real HTTP routes, disposable PostgreSQL fixtures, and deterministic time controls. No step-up program, password-policy review, lockout/rate-limit review, login-CSRF redesign, exhaustive route matrix, concurrent in-flight revocation guarantee or manual UI belongs to this package. Existing tests containing incidental step-up assertions may run without implying that surface was reviewed.

Observed code matters to acceptance:

- `LoadSession` deliberately clears an invalid cookie and continues anonymously; it is not itself an authorization gate. `RequireCSRF` permits GET/HEAD/OPTIONS and requests lacking a loaded session. Therefore tests must prove the subsequent real handler/tenant gate refuses protected operations; middleware-only status checks would miss a wiring bypass.
- `Service.LoadSession` checks idle/absolute time and touches eligible sessions; actor suspension is checked elsewhere (`Describe`/authorizer). A suspended session may first receive CSRF 403 on an invalid-token write. Test suspension with the correct original token to reach its real actor-status gate; do not demand one precedence for every invalid combination.
- `cmd/api/main.go` mounts LoadSession before pre-tenant RequireCSRF and tenant RequireCSRF -> RequireTenantContext -> route handlers/idempotency. The selected new proof must exercise `newRouter` or explicitly distinguish a composed middleware probe from actual router coverage.
- Logout intentionally returns idempotent 204 and clears a cookie even when anonymous. Login is public. Neither is a valid negative-control endpoint for proving every invalid session receives 401. Session timestamps, rejection audit and session cleanup may change; protected business rows/receipts/outbox must not.

## Existing evidence to rerun

Run these selected names with `go test -json -count=1 -p=1 -parallel=1`, exact anchored `-run` expressions, finite timeouts and saved JSONL receipts. Do not run live-workspace `./...`.

| Package | Exact selected existing tests |
| --- | --- |
| `./internal/identity/domain` | `TestNewTokenIsRandomAndLongEnough`, `TestDeriveCSRFTokenIsStableSecretAndComparedSafely`, `TestEvaluateIdleAbsoluteAndStepUp` |
| `./internal/identity/application` | `TestSessionExpiryByIdleTimeoutAndAbsoluteLimit`, `TestTouchIsThrottled`, `TestLogoutAndRevokeAllForActor`, `TestStoredRowsNeverContainThePasswordOrTheSessionID` |
| `./internal/identity/transport/http` | `TestLoginSetsAHardenedCookieAndReturnsTheCSRFToken`, `TestLocalDevelopmentUsesTheUnprefixedCookieName`, `TestGetSessionRequiresTheCookie`, `TestStateChangingCallsNeedTheCSRFToken`, `TestStaleCookieIsClearedAndTreatedAsAnonymous`, `TestSuspendedAccountEndsTheSessionOnTheNextRequest`, `TestLoggingInAgainReplacesTheBrowsersOldSession`, `TestASecondDeviceDoesNotEndTheFirstOnesSession` |
| `./cmd/api` | `TestClaimAuthorityReceiptRequiresCurrentSession` plus the bounded new composed-router cases below |

Use approximately 5m timeout per identity scope and 10m for selected API scope; adjust only on actual fixture cost, not by accepting partial/timed-out results. Enumerate the selected top-level tests before execution and reconcile actual events so a typo/empty regex cannot masquerade as a pass. No DB-backed skip is acceptance.

## Meaningful gaps and bounded additional proof

Existing CSRF coverage exercises POST logout, including another session's token, then successful logout. Existing expiry/revoke coverage is application-level; suspension coverage is GET session. This is good reusable evidence but does not directly prove tenant business mutations, receipt retrieval or all unsafe-method branches stop before effects.

Assign one explicit Sol (`gpt-6-sol`) to implement a small dedicated test file and inspect the relevant wiring, reusing fixtures. Prefer approximately three table-driven tests over multiplying aggregate scenarios:

1. **Session validity at the real router.** For fresh isolated cases: missing cookie, fabricated/stale cookie, idle expiry, absolute expiry with recent activity, logout/revoke-all, and actor suspended after login. Send a selected protected tenant GET and a valid, otherwise authorized business command with the original correct CSRF token. Assert 401/UNAUTHENTICATED for absent/expired/revoked session and the current actor-status refusal for suspension; no protected representation, business mutation or successful receipt/outbox event. Expiry/suspension changes affect only test fixtures. Prefer fake clock where injectable; otherwise age only the disposable session rows. Never change system clock. Include a valid-session positive control for the same command so a universally denied fixture cannot pass.
2. **CSRF before protected effects.** With a live authorized session, test omitted token, malformed token, another simultaneously live session's token, and old token after browser session replacement against a valid current cookie. For a selected real tenant mutation verify 403/CSRF_TOKEN_INVALID, unchanged target version/status and receipt/outbox state; the valid matching token succeeds once. Cover POST/PUT/PATCH/DELETE at the shared middleware level with a counted terminal handler, and GET/HEAD/OPTIONS passing through as safe methods. Only assert real-route integration for methods/routes actually mounted; the counted middleware proof is not a claim about invented API endpoints. Existing domain constant-time code inspection does not prove timing resistance experimentally.
3. **Saved-result disclosure gate.** Reuse one existing real command receipt: replay with missing/wrong CSRF and with a now invalid session, asserting refusal without returning saved successful bytes or changing effects. Then prove valid-session/matching-token replay retains exact prior success bytes and no repeated command effects. Existing claim session test may already supply the invalid-session portion: extend/reuse it rather than duplicate the full fixture. Do not expand into every aggregate receipt or post-lock concurrency permutation.

Sol should first confirm each gap against existing tests; reuse any equivalent coverage found. Do not treat these observations as discovered production vulnerabilities. If a concrete bypass appears, fix the smallest responsible middleware/handler seam and add its regression. Any behavioral change needs independent explicit Sol review and relevant adjacent tests. New refusal codes, if genuinely required, must follow the existing Turkish problem-detail contract; prefer existing codes over contract churn.

## Root execution and preservation

Root alone owns runtime credentials and executions. Use only an ownership-verified private PostgreSQL 56432 through `KAPSORA_TEST_ADMIN_DATABASE_URL`; durable 5432 and existing demo accounts/objects are out of scope. Reuse established start/stop helpers, but inspect endpoints and ownership before running. Keep DB credentials and session/CSRF values out of output; tests use disposable synthetic identities. Preserve the dirty worktree and record a finite source/contract baseline before changes.

Serialize DB-backed runs; record exact selected commands, pass/subtest/skip counts and frozen-source hashes. Check Go formatting, focused vet/pinned lint and compile for touched packages. With test-only changes no app rebuild/reload, frontend test campaign, scanner rerun, SQL generation or migration is needed. A production fix justifies the affected broader checks and established app-only reload/readiness workflow. Independent review is useful for consequential fixes; routine receipt reconciliation stays with root or explicit Luna (`gpt-6-luna`) only if genuinely independent documentation work exists.

At closeout prove no leftover owned fixture DBs/clients, stop only the owned private cluster, confirm API/UI/native readiness and original service ownership, and preserve durable demo data. Source hashes must match the accepted final test source; distinguish composed reruns from one final-source campaign. Do not count overlapping review runs twice.

## Deliverable and stop

Write `docs/delegation/I10-04-session-csrf-verification-report.md` with a compact case -> layer/route -> expected/actual refusal -> protected-effects evidence map; store ignored receipts under `tmp/i10-04-session-csrf-verification/`. Update only concise WP-I10-04/ROADMAP status pointers on actual acceptance.

Stop when selected existing and gap-closing tests pass without skips, protected effects and saved bytes remain inaccessible for rejected requests, positive controls/replay succeed, any demonstrated defect is fixed/retested, and owned-resource cleanup/readiness/source stability are recorded. A successful checkpoint does not close all authentication, step-up, lockout, rate limits, identifier/log review, external integrations, penetration testing, manual UI or institutional acceptance. No additional automatic package is included here.
## Outcome (2026-10-17)

The bounded session validity/CSRF checkpoint is COMPLETE LOCALLY. The accepted six-scope final-source campaign passed 158 top-level / 293 including-subtest tests, zero failures/skips; all 16 originally selected tests were reconciled across 1,216 stable source files. See the [verification report](I10-04-session-csrf-verification-report.md). WP-I10-04 remains ACTIVE; manual UI, full hosted CI, external and institutional acceptance remain open. The next recommended bounded package is login lockout and per-client rate limits; it was not part of this checkpoint.
