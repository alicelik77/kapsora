# I10-04: login request integrity and session preservation

**COMPLETE LOCALLY (2026-10-17, Europe/Istanbul).** Final composed acceptance passed; WP-I10-04 remains ACTIVE. The six Go scopes passed 166 top-level / 356 including-subtest tests with zero failures or skips; 35 web tests passed. Source and inventory drift were zero across 1,385 files. See the [verification plan](I10-04-login-integrity-verification-plan.md) and ignored receipts under `tmp/i10-04-login-integrity-verification/`.

## Finding and bounded change

The baseline composed API checks confirmed two failures: a rejected login deleted the browser's existing usable session before credentials were checked, and login accepted `text/plain` JSON and a second trailing JSON value. The retained baseline receipt records both failed-credential subcases and both invalid-representation subcases; neither test was skipped.

Login now validates its own request representation before credential work. It requires one `application/json` media type (an optional `charset=utf-8` parameter is allowed), one non-null JSON object with required non-null string `username` and `password` fields, no unknown fields, optional trailing whitespace only, and an EOF check within the 4 KiB body limit. Media refusals use **415 `UNSUPPORTED_MEDIA_TYPE`**; malformed, missing, or extra body content uses **400 `INVALID_REQUEST_BODY`**.

When browser origin metadata is present, login validates it against the browser-facing origin formed from the preserved request Host and trusted secure-transport configuration. Foreign, malformed, contradictory, or otherwise invalid origin metadata is refused as **403 `LOGIN_ORIGIN_REJECTED`**. Missing Origin and Fetch Metadata remain supported for native JSON clients. Forwarded Host/Proto headers are not used as authorization inputs. This fits the current same-origin Vite proxy behavior: the browser retains its frontend port in Host/Origin while `/api` is proxied to Go with `changeOrigin:false`.

Rejected representation, origin, and credential attempts preserve a previously usable session. Successful replacement creates the new session and removes only the replaced session in one PostgreSQL transaction; cookies and success audit follow confirmed commit. Unrelated device sessions remain intact. Existing session loading may touch activity before the login handler rejects a request; the guarantee does not resurrect invalid, expired, or suspended sessions.

## Final evidence

| Check | Result |
| --- | --- |
| Baseline reproduction | Both failed-credential cases and both `text/plain` / trailing-JSON cases failed as expected before the fix; zero skips. |
| Focused implementation checks | 6 top-level tests / 34 including subtests passed; zero failures or skips. |
| Final composed Go campaign | 166 top-level tests / 356 including subtests passed across six scopes, with zero failures or skips. This combines the five unchanged scopes (domain 11/11, application 40/55, PostgreSQL 4/36, HTTP 91/181, rate-limit 4/4) with the corrected API selection (16/69). |
| API selection correction | The initial API selection had 14 passes and 2 fixture failures: two existing malformed-JSON limiter fixtures omitted Content-Type and correctly received 415 instead of expecting 400. Root added `Content-Type: application/json` to exactly those two requests in `cmd/api/login_abuse_verification_test.go`, without weakening assertions. The corrected selection passed 16 top-level / 69 including-subtest tests, zero failures or skips. |
| Web tests and checks | 35 tests passed, zero failures or skips; workspace typecheck, ESLint, and Prettier passed. |
| Static Go checks | 123 Go files formatted; vet, pinned lint, API build, all command builds, and diff check passed. |
| API generation | Go and TypeScript generation passed and repeated outputs were stable. |
| Independent review | Findings on IPv4-mapped IPv6 distinction, invalid authority forms, required string fields, and raw mock authority validation were resolved. Review confirmed transaction ordering and documented the limitations below. |
| Source inventory | Final inventory contains 1,385 files versus 1,366 baseline files: 4 new files within the source roots and 15 i18n coverage files added after the original baseline; 10 existing paths are modified. Final source and inventory drift were both zero. The ignored `.env` local configuration edit is recorded separately and is excluded from this source inventory; other environment values were preserved. |

Final acceptance combines the five unchanged Go scopes with the corrected API selection; the initially failing API fixture run is not represented as an all-green run. Private PostgreSQL cleanup stopped database 56432 after confirming zero other clients, zero fixture databases, and no remaining test listener. App-only reload at 00:04:40Z found API, Admin, Provider, and Member healthy, with listeners owned, native PIDs unchanged, and no seed or migration. Five HTTP probes through the three Vite proxies passed: malformed same-origin JSON returned 400 on each app port, a foreign origin returned 403, and text media returned 415. None issued a cookie, and no credentials were attempted.

The first same-origin probe exposed local configuration: ignored `.env` had `KAPSORA_ENV=local` but omitted `KAPSORA_COOKIE_SECURE`, whose secure default prevented the expected HTTP development-origin flow. The launcher-consumed `.env` was explicitly set to `KAPSORA_COOKIE_SECURE=false`; the receipt confirms other settings and production defaults were unchanged. A separate invalid synthetic-cookie probe returned 401 and verified cookie clearing with the local unprefixed, non-Secure cookie. No valid login or new session was created. Earlier, a .NET probe attempt returned 502 while equivalent curl calls returned the expected codes; the final HTTP probes disabled `ExpectContinue` for small browser-style JSON requests. This does not establish general `100-continue` compatibility or browser cookie delivery.

## Transaction and review limits

The PostgreSQL transaction covers insertion of the replacement session and deletion of the prior session. `RegisterSuccess` and optional password rehash happen before that transaction, so those effects can persist if session storage later fails. A communication failure during COMMIT can leave the outcome ambiguous; the application cannot claim that such a failure proves rollback. The session loader can touch activity before login rejects the request. Successful-login audit is best effort and runs only after confirmed commit.

Verification covers the actual API router for login request representation, same-origin and rejected-origin cases, successful session replacement, failed-login session preservation, and replacement transaction rollback on insertion/deletion faults. The login-specific HTTP validator and mock handler cover the tested request boundaries and refusal codes; shared JSON handlers and global origin middleware were not broadened. The API contract records the 400/415/403 behavior, and generated Go and TypeScript outputs passed repeat-stability checks.

Deployment review confirmed that the maintained nginx proxy snippet forwards the original Host, including an explicit port, through `$http_host`. See the nginx [`proxy_set_header` documentation](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_set_header). This is configuration review, not a live nginx or Caddy deployment test.

No browser exploit delivery or cross-site cookie-delivery proof was run. Unit and HTTP protocol-input tests do not establish browser exploitability. Manual UI, full hosted CI, live deployment, and institutional acceptance are outside this checkpoint.

## Scope and remaining claims

No further verification remains for this local checkpoint. The final receipts record test scopes, static checks, generation stability, review, source freeze, cleanup, reload, live proxy probes, and local cookie configuration. The checkpoint does not claim a successful credentialed live login, browser exploit delivery, `100-continue` compatibility, live nginx/Caddy deployment, manual UI, full hosted CI, external integration, or institutional acceptance. WP-I10-04 remains ACTIVE.

The next assessment is [after-login-integrity password-change consistency](I10-04-after-login-integrity-next-assessment.md); it has not started as part of this verification.
