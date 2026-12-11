# I10-04: session validity and CSRF verification

**COMPLETE LOCALLY (2026-10-17, Europe/Istanbul).** The six-scope final-source campaign passed 158 top-level / 293 including-subtest tests, with zero failures or skips. All 16 originally selected test names were reconciled. The broader WP-I10-04 remains ACTIVE. See the [verification plan](I10-04-session-csrf-verification-plan.md).

## Finding and bounded fix

Before the fix, a suspended actor's existing session remained loadable: application `LoadSession` returned no error. The composed API probe observed protected claim GET **200**, claim creation POST **201**, and tenant-switch POST **200**, where the check expected **403 `ACTOR_SUSPENDED`**. This was a concrete session validity defect, not a finding about CSRF token comparison.

The fix checks actor status while loading a session and deletes sessions for suspended or deleted actors. HTTP middleware carries a request-local, route-neutral marker when it clears a cookie because its actor is suspended. The first protected request with that cookie returns 403 `ACTOR_SUSPENDED`; the cookie and session have then been cleared/deleted, so a later request carrying only that stale cookie follows the anonymous path and returns 401 `UNAUTHENTICATED`. Public login and logout keep their intended behavior; no path exceptions were added. A valid active session can still log in, change tenant and use protected operations.

## Case and evidence map

| Case | Layer and selected route | Expected result and protected-effect check | Final result |
| --- | --- | --- | --- |
| Suspended actor | Application `LoadSession`; composed API claim GET, claim-create POST and tenant-switch POST | First request returns 403 `ACTOR_SUSPENDED`; no protected effect. A later stale-cookie request returns 401 `UNAUTHENTICATED`. | Passed in the final HTTP/API/PostgreSQL campaign. |
| Missing, fabricated, idle-expired, absolute-expired, logged-out or revoked session | Composed API `GET /api/v1/claims/{id}` and `POST /api/v1/claims/` | 401 `UNAUTHENTICATED`; no protected representation or business, receipt, outbox or version effect. | Passed. |
| Missing, malformed, other-live-session or replaced-session CSRF token | Composed API `POST /api/v1/claims/` | 403 `CSRF_TOKEN_INVALID`; no business, receipt, outbox or version effect and no saved-success disclosure. | Passed. |
| Matching CSRF token and valid session | Composed API claim creation and idempotent replay | Command succeeds once; exact saved response replays without repeating effects. | Passed. |
| Saved successful receipt | Composed API claim-create replay | Missing/wrong CSRF returns 403; revoked session returns 401. Neither returns saved success bytes or repeats effects. Valid replay preserves the exact body, ETag and replay marker. | Passed, including the existing current-session receipt regression. |
| Method gate | Synthetic session at shared `RequireCSRF` middleware | POST/PUT/PATCH/DELETE reject missing, wrong and other-session tokens before the counted handler; matching token reaches it once. GET/HEAD/OPTIONS pass without a token; anonymous writes continue to downstream authorization. | Passed. This proves shared middleware method gating, not real-route coverage for all four verbs. |
| Public route controls | HTTP login/logout with suspended cookie | Login can establish a session for another active actor; logout remains idempotent and clears the cookie. | Passed. |

The synthetic method-gating proof and composed-router cases serve different purposes. The latter use actual mounted claim and session routes. Protected-effect checks compare the fixture's business, receipt, outbox and version counters; they are not general content-digest claims. No guarantee about revocation racing an already in-flight request is made.

## Final verification and cleanup

The final-source campaign was freshly run across six scopes: identity core **8/14**, domain **11/11**, application **40/55**, HTTP **89/153**, PostgreSQL **4/36**, and authenticated API **6/24** (top-level / including subtests). Total: **158/293**, zero failures, zero skips. Database-backed scopes ran serially; the database-free core scope ran independently against the same frozen source. Earlier reproduction and method-gate runs do not contribute to these totals. The pre-fix reproduction failures remain retained as diagnostic history.

All 16 original required test names were present and reconciled. The frozen maintained-source inventory contained **1,216 files** with zero source or inventory drift. Eight changed paths were accepted: three production files (`internal/identity/application/login.go`, HTTP `middleware.go`, and `context_middleware.go`), the invitation test's corrected expected code, and four new tests across application, HTTP and `cmd/api`. API generation remained unchanged. Static checks passed: 119 Go files formatted, vet, pinned golangci-lint 2.14.0, API build and diff check all exited 0. Independent Sol review found no production issue and did not add test counts.

Cleanup stopped only private PostgreSQL 56432 at **22:48:52Z**, after confirming zero other clients and test databases. Its listener was absent after shutdown; durable PostgreSQL 5432 remained up and API/UI readiness returned 200. App-only reload at **22:49:14Z** found API/Admin/Provider/Member healthy, listener ownership verified and native process IDs unchanged, with no seed or migration. These UTC times fall on 2026-10-16, corresponding to 2026-10-17 in Istanbul. Acceptance fixtures used only disposable databases.

Receipts, exact test selections, diagnostic reproductions, source hashes, static checks, independent review and runtime closeout are retained under `tmp/i10-04-session-csrf-verification/`; `receipt.json` records final acceptance.

Full hosted CI, manual UI, external integration, deployment and institutional acceptance remain unclaimed. Step-up, broader authentication review, login lockout/per-client rate limits and external penetration testing remain separate. This campaign does not claim concurrent in-flight revocation safety. The next recommended bounded package is Astra's login lockout and per-client rate-limit review; it has not started here.
