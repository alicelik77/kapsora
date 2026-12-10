# I10-04: login abuse-control verification

**COMPLETE LOCALLY (2026-10-17, Europe/Istanbul).** Eight final-source scopes passed **41 top-level / 93 including-subtest tests**, with no failures, skips or missing selections. All 12 existing tests required by the [Astra plan](I10-04-login-abuse-verification-plan.md) were reconciled. WP-I10-04 remains ACTIVE.

## Finding and correction

The pre-change actual-router reproduction confirmed that different claimed external clients behind one loopback proxy consumed a shared API login bucket: five malformed login requests reached the handler (400), the next claimed client received 429, and another actual peer retained its own bucket. This was the previous untrusted-peer behavior, not a failing test or a forwarded-header bypass. The same test remains a valid default-no-trust regression.

The API now accepts a configurable `KAPSORA_TRUSTED_PROXY_CIDRS` list. It defaults to empty. Only a matching immediate socket peer can supply one valid IP literal in `X-Real-IP`; missing, malformed, repeated or list-valued headers fall back to the socket peer. `X-Forwarded-For` and `Forwarded` cannot choose the address. IPv4-mapped addresses are normalized; invalid CIDRs and `/0` fail configuration loading. Original `RemoteAddr` is preserved. One context resolver supplies anonymous rate keys and audit/session source metadata, including the adjacent anonymous invitation route.

Both `.env.example` and the installer leave trust **disabled**. An installation behind nginx/Caddy still aggregates clients until its operator applies the documented narrow proxy setting. The [deployment runbook](../runbooks/deploy-single-server.md) describes the single-host loopback listener and explicit `127.0.0.1/32,::1/128` opt-in. This is configurable support with verified opt-in behavior, not a claim that an untouched production installation has been corrected or activated. The local demo environment was not changed to trust proxies.

nginx already overwrites `X-Real-IP`; Caddy now explicitly overwrites it from its socket peer. The nginx login location now sets `limit_req_status 429`. Its response is still an edge response, not the API's problem JSON/`Retry-After` contract. Directive and placeholder semantics were checked against [nginx documentation](https://nginx.org/en/docs/http/ngx_http_limit_req_module.html), [Caddy placeholders](https://caddyserver.com/docs/caddyfile/concepts) and [Caddy reverse proxy directives](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy). Neither proxy was started or deployed in this checkpoint.

## Evidence

| Proof | Layer and result |
| --- | --- |
| Account threshold and reset | Real router: normalized usernames share one account counter; successful login below threshold resets it; threshold-setting failure remains 401, subsequent correct password is 403 `ACCOUNT_LOCKED` with no new session. Another account still logs in. Aging only the disposable lock row permits a successful login and clears the counter/lock. Existing application tests also cover parallel failures without lost increments. |
| Initial unknown/wrong credentials | Real router: matching public type/title/detail/status/code and no cookies for an unknown username and an unlocked account with a wrong password. Locked-account responses deliberately differ; no general account-enumeration or timing-equivalence guarantee is claimed. |
| Rate refusal before login effects | Real PostgreSQL bucket: configured burst reaches malformed-body handling; subsequent wrong and correct credentials receive 429 `RATE_LIMITED`, positive integer `Retry-After` and problem JSON. Port/query/forwarding-header changes and an existing cookie do not escape the bucket. Credential failure count, session count and login-audit count remain unchanged; the existing session remains usable. |
| Controlled refill | Aging the isolated bucket timestamp refills it; the next wrong login reaches exactly one credential failure and login-audit event, without creating a session. Memory-clock refill and concurrent PostgreSQL burst tests also pass. |
| Trusted client separation | Real router: exhausting client A through a configured trusted peer does not block client B. Conflicting secondary forwarding headers are ignored. A successful login records the same resolved client IP in both session and audit rows. |
| Untrusted provenance | Default-no-trust router ignores claimed client headers. A successful direct request outside the trusted CIDRs records the actual socket peer in session/audit metadata. |
| Strict resolver/configuration | IPv4, IPv6, mapped IPv4, original-peer preservation, absent/repeated/list/port/zone/space-valued headers, invalid peers and invalid configuration pass focused checks. |
| Adjacent regressions | Selected session/CSRF tests, saved claim receipt gate, public login/logout, anonymous invitation rate boundary and router readiness pass. |
| Limiter-store failure | A stub failure proves the existing middleware logs a warning and permits the handler once, without claiming rate-limit headers. This intentional fail-open policy was not changed. |

The rate-effect checks measure database state and cookies. Middleware ordering establishes that a 429 occurs before the login handler; no password-CPU instrumentation or statistical timing experiment was performed. Session loading precedes the login limiter and can refresh an existing session's activity timestamp, so this report does not claim that a rate-refused request performs zero database work.

## Final campaign and preservation

All commands use `go test -json -count=1 -p=1 -parallel=1` with saved anchored selections and finite timeouts. Database-backed scopes ran serially against private PostgreSQL **56432**. Exact commands and selected/executed-name reconciliation are in `tmp/i10-04-login-abuse-verification/*-receipt.json` and `*-selected.json`.

| Scope | Top-level / including subtests |
| --- | ---: |
| Client address resolver | 2 / 14 |
| Configuration | 4 / 4 |
| Audit HTTP metadata | 1 / 1 |
| Rate limiter | 4 / 4 |
| Identity domain selection | 2 / 2 |
| Identity application selection | 5 / 5 |
| Identity HTTP selection | 13 / 33 |
| Actual API selection | 10 / 30 |
| **Total** | **41 / 93** |

This is a fresh final-source campaign; the earlier baseline and agents' focused checks are not added to its totals. Formatting covered 57 Go files. Focused vet, pinned golangci-lint 2.14.0, API build, all `./cmd/...` builds and whitespace checks passed; `bash -n deploy/install.sh` passed. Independent Sol review found no concrete new trust-boundary bypass and explicitly confirmed the installer opt-in limitation.

The accepted snapshot contains **1,230 maintained source/configuration files** with zero source or inventory drift. Fourteen paths differ from the 1,226-file starting inventory (four new files); the deployment runbook is a separate documentation change. No schema, migration, generated API contract or authentication threshold changed.

Cleanup at **2026-10-16 23:29:01Z** found zero other test clients or leftover fixture databases, then stopped only private PostgreSQL 56432. App-only reload at **23:29:24Z** left API/Admin/Provider/Member healthy with owned listeners; PostgreSQL, MinIO, ClamAV and Mailpit process IDs were unchanged. No seed or durable migration ran. These UTC times correspond to 2026-10-17 in Istanbul. Final acceptance and runtime evidence are in `receipt.json`, `cleanup.json`, `reload.json`, `static-receipt.json`, `deployment-review.json` and `independent-review.json` under the evidence directory.

## Remaining boundaries

Limiter-store errors still permit login processing. No WAF, live proxy, multi-hop ingress or outage protection was validated. The atomic failure counter prevents lost updates; already-running failures can exceed the threshold or extend its deadline, despite older comments claiming no overshoot. Lockout concurrency serialization and general enumeration resistance are not new guarantees of this checkpoint.

Manual UI, hosted full CI, deployment and institutional acceptance remain open. Astra recommends a separate **login request integrity and existing-session preservation** checkpoint next: reproduce form-compatible/cross-origin bodies, trailing JSON and failed replacement logins, then prove any minimal correction with session/cookie effects and valid controls. Those handler behaviors remain unverified here; the rate-limiter outage policy remains a separate deployment decision.
