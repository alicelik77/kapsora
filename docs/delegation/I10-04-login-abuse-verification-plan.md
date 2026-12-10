# I10-04: login abuse-control verification plan

Date: 2026-10-17. Planning: Astra (`gpt-6-astra`). Assessment only; no tests, services or database operations ran. This finite checkpoint follows session/CSRF verification and addresses the remaining WP-I10-04 login lockout/rate-limit evidence gap.

## Observed behavior and scope

`cmd/api/main.go` applies a per-client PostgreSQL limiter to POST `/api/v1/session/login`: 10 tokens/minute, burst 5, before the login handler. `anonymousScope` always selects client-address scope, even when a cookie exists. `ScopedKey` strips the RemoteAddr port and ignores query/body; it does not trust forwarding headers. The router deliberately avoids chi RealIP until deployment ingress trust is established. Account lockout is separate: 10 consecutive failed passwords, 15-minute lock, reset on successful authentication. SQL increments failures atomically; existing concurrent tests already exercise lost-update prevention.

The limiter intentionally fails open on store errors and skips an empty client key. Record these current behaviors and their limits; this checkpoint does not silently change outage policy, accept deployment risk or claim a WAF exists. Empty/malformed RemoteAddr manufactured by an httptest request is not automatically a remotely exploitable bypass: real net/http supplies a peer address. Evaluate only a concrete reachable defect before changing production behavior.

Scope is this login entry route, its account counters, limiter buckets and address provenance. Exclude invitations, step-up, password-policy redesign, general API capacity, distributed load tests, external proxy/WAF deployment, CAPTCHA/MFA, manual UI and institutional acceptance. Do not turn existing distinct ACCOUNT_LOCKED/ACTOR_SUSPENDED responses into a new account-enumeration design project. Unknown-user versus wrong-password public equivalence is in scope; statistical timing certification is not.

## Existing exact tests

Root runs selected tests with `go test -json -count=1 -p=1 -parallel=1`, anchored names and finite timeouts (5m per scoped package; 10m for composed API proof). Use private PostgreSQL 56432 only. Enumerate names and reconcile events; no silent empty selection or DB skip is acceptance.

| Package | Existing selected names |
| --- | --- |
| `./internal/identity/domain` | `TestLockout`, `TestNormalizeUsername` |
| `./internal/identity/application` | `TestLoginSucceedsAndIsCaseInsensitive`, `TestUnknownUserAndWrongPasswordAreIndistinguishable`, `TestLockoutAfterRepeatedFailuresAndResetOnSuccess`, `TestParallelWrongPasswordsAreAllCounted`, `TestSuspendedActorCannotLogInEvenWithTheRightPassword` |
| `./internal/platform/ratelimit` | `TestMemoryBucketMath`, `TestPostgresLimiterNeverExceedsBurstUnderConcurrency`, `TestMiddlewareReturns429WithRetryAfterAndIgnoresQueryAndBody` |
| `./internal/identity/transport/http` | `TestWrongPasswordReturns401AndNoCookie`, `TestLoginSetsAHardenedCookieAndReturnsTheCSRFToken` |
| `./cmd/api` | New narrowly named actual-router tests described below; reuse existing fixture infrastructure |

The existing application lockout expiry test advances its fake clock and also adjusts its isolated credential row. Report that as controlled expiry proof, not elapsed real-world lock duration. Existing PostgreSQL limiter concurrency and memory-clock refill tests can be reused; no need to duplicate them as large HTTP concurrency campaigns.

## Meaningful added proof

One explicit Sol (`gpt-6-sol`) should inspect existing helpers and implement only missing focused cases, preferably two or three table-driven tests in a dedicated API file. Production fixes are conditional on reproduction.

1. **Actual-router rate limiting before login effects.** Use `newRouter` with the real PostgreSQL limiter and valid isolated login infrastructure. Verify the configured burst admits five attempts and the next immediate attempt returns 429/RATE_LIMITED with positive integer Retry-After and the existing Turkish problem shape. Avoid timing flakiness from expensive Argon2: malformed-body requests can consume the initial burst quickly, then the denied request can carry an otherwise valid credential. Confirm denied requests create no session/success audit and do not increment account failure counters. A delegated credential-repository spy can prove the handler performed no password lookup/work if the fixture permits it without production seams; otherwise distinguish middleware ordering inspection from directly measured password-call evidence. Do not infer zero password CPU solely from unchanged DB rows.
2. **Client key integrity and controlled recovery.** Same peer IP with different source ports, spoofed X-Forwarded-For/X-Real-IP/Forwarded, different usernames, query/body values or an existing cookie must share the login bucket. Another genuine peer IP must have an independent bucket. Include normal IPv4 and bracketed IPv6 peer forms at the key level; verify actual-router forwarding headers cannot replace the peer source recorded in session/audit metadata on a successful control login. Keep IP fixtures synthetic and avoid logging credentials. Prove refill/recovery using controlled isolated bucket timestamps or an injected test clock for the unit layer; do not sleep through real windows or change machine time. Existing unit refill evidence can compose with a single DB/router recovery check.
3. **Actual-router lockout independent of IP.** Use multiple synthetic peer IPs so the per-client burst does not hide the account threshold. Wrong passwords for normalized variants of one username count toward the same account; the threshold-setting attempt still returns INVALID_CREDENTIALS, while a subsequent correct password returns the existing ACCOUNT_LOCKED error without a new session. A different account remains usable. Before threshold, successful login resets counters; after controlled expiry, correct login succeeds and clears failed_attempts/locked_until. Reuse application tests for exhaustive counter/reset concurrency; the router case only proves wiring, refusal and side effects. Unknown account and wrong password should return matching public status/code without cookies. Audit category differences may legitimately remain internal.

Document the limiter outage path by code inspection and, if not already covered, one small stub-limiter test showing the current intentional continuation plus warning. This is residual-behavior evidence, not permission to change availability policy. An error-path source/log issue actually exposed during this inspection can get a bounded fix; no speculative general logging audit.

## Ownership and validation

Root records source/contract/runtime baseline before edits, owns all private DB setup, credential handling, serialized execution and final acceptance. Do not use demo accounts, durable PostgreSQL 5432 or live API login attempts for this campaign. No native-service restart, seed or durable migration. Preserve all unrelated dirty files; no staging/reset/stash.

Useful independent work: while Sol owns the bounded API tests, a second explicit Sol can perform read-only review of login handler ordering, limiter key/address provenance and failure-counter SQL, then review any substantive patch. Give disjoint file ownership and do not duplicate root's test campaign. Do not spawn a documentation agent merely to satisfy model preferences; root can reconcile receipts directly.

Run formatting, scoped vet/pinned lint, compile and the selected regression scopes on final source. If a real common-middleware/application fix appears, broaden only affected adjacent session/CSRF tests and obtain independent review. Test-only work needs no app reload/frontend/scanner rerun or SQL generation. A production change uses the established app-only build/reload/readiness workflow. Preserve raw failures and distinguish corrected reruns from one all-green final-source run.

## Completion and stop

Publish `docs/delegation/I10-04-login-abuse-verification-report.md` and ignored `tmp/i10-04-login-abuse-verification/` receipts. Include exact selected commands/counts, request-layer evidence, source hashes, expected counter/bucket/session effects, actual client-trust assumptions, outage-policy limitations and dispositions. Root verifies zero leftover owned fixture DBs/clients, stops only its private cluster and confirms durable API/UI/native readiness. Update concise WP-I10-04/ROADMAP pointers only after acceptance.

Stop when the selected suite and added router proofs pass without skips, threshold/refill/reset and address isolation are evidenced, rejected requests have no prohibited login effects, positive controls pass, any demonstrated defect is fixed/retested, and resource/source preservation is recorded. Do not claim deployment-grade distributed abuse prevention, fail-closed outage protection, full authentication review or institutional acceptance. No follow-on campaign is included.

## Concrete ingress finding and bounded plan amendment

Root/Sol identified a reproducible configuration mismatch: shipped nginx and Caddy proxy to local API port 8080, while application rate keys read the TCP peer. Thus distinct external clients share the loopback login bucket behind these templates. Nginx has a separate per-IP limit; Caddy explicitly relies on the API limiter unless an optional module is installed. ADR-022 requires a per-address first layer plus per-account lockout. Correcting this source/template mismatch is justified within this checkpoint; no live deployment is authorized or claimed.

Select one minimal explicit trusted-ingress contract, preferably a validated configurable list of trusted proxy peer CIDRs (default empty) plus a single overwritten `X-Real-IP` address header. Trust that header only when the immediate TCP peer matches the configured list; accept exactly one valid IP literal, otherwise fall back to the actual peer. Ignore X-Forwarded-For and Forwarded for this single-hop contract. Shipped nginx already overwrites X-Real-IP with `$remote_addr`; make Caddy explicitly overwrite it from its actual immediate client address, and document the exact local-proxy CIDRs required for opt-in. Do not auto-trust loopback, arbitrary forwarded headers, all private ranges or a broad internet CIDR; invalid configuration should fail validation. Multi-hop/cloud-ingress chains remain unsupported unless separately specified. Do not derive trust from a client header.

Use one common resolution policy for anonymous rate-limit keys and audit/session source metadata, preserving access to the original socket peer for the trust check. Prefer one small shared helper/middleware with focused tests over separate divergent parsers. Review the small adjacent invitation anonymous-route consumer because it shares the helper; this is address-provenance regression coverage, not an invitation business-flow review. Keep default no-trust behavior unchanged. A recorded malformed/missing trusted header fallback may aggregate clients, but cannot create an attacker-chosen bucket.

Required additional proofs: two external IPs through a configured trusted proxy get distinct login buckets; clients with the same resolved address share a bucket despite changed source port or spoofed secondary forwarding headers; untrusted direct peers cannot select a bucket using X-Real-IP; missing/malformed/multiple-value header falls back to peer; IPv4/IPv6 trust and invalid CIDR handling are deterministic; session/audit source follows the same resolved address; unchanged default configuration ignores all forwarding headers. Validate shipped nginx/Caddy header-overwrite text against the chosen contract; do not claim running proxy acceptance without executing an actual authorized local proxy test.

Keep login thresholds and lockout parameters unchanged unless a separate concrete requirement emerges; adding trusted-ingress configuration satisfies the relevant deployment flexibility need without a broad authentication-settings project. Require independent Sol review of trust parsing, shared-consumer effects and template configuration before root final acceptance. If source changes, run affected config/audit/ratelimit tests plus the selected login and previous session/CSRF regressions, focused static/build checks and root's established app reload/readiness workflow.

Limiter-store failure remains intentionally fail-open in current source. ADR-022 defines two layers but does not establish a validated WAF or explicit outage guarantee. Add the small failure-path proof and record this residual honestly; the trusted-ingress fix does not remove or accept that risk. Do not silently change outage policy or present the nginx limiter as protection for every deployment.

## Outcome (2026-10-17)

The [verification report](I10-04-login-abuse-verification-report.md) closes this bounded checkpoint locally: 41/93 tests across eight final-source scopes, zero failures/skips, all 12 required existing tests reconciled, 1,230 source/configuration files stable, independent review and runtime cleanup/readiness complete. Proxy trust remains an explicit operator setting, blank in the installer. Live proxy/WAF and limiter-store outage protection are not accepted by these results. WP-I10-04 remains ACTIVE; the next separately recommended package is login request integrity and existing-session preservation.
