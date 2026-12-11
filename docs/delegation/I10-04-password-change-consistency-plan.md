# I10-04: password-change consistency verification plan

Date: 2026-10-17. Planning/decomposition: Astra (`gpt-6-astra`). No tests/runtime changes performed. This finite package precedes the consolidated controlled-customer-test release checkpoint; it is not the start of another open-ended authentication audit.

## Inspected defect candidate and implementation boundary

`Service.ChangePassword` currently calls SetPassword, DeleteByActor and CreateWithMeta separately. Caller recreation uses empty metadata. Existing application and HTTP tests cover success and validation, not intermediate persistence failure. Reproduce exact partial-state/metadata effects first; do not label a network exploit without evidence.

One explicit Sol owns a minimal transactional port/adapter if reproduction confirms the issue. Hash and verify outside a long transaction, then revalidate the expected credential hash/version, actor eligibility and caller session under an agreed lock order before committing. Atomically update password/counter/must-change fields and delete only other actor sessions. Preserve the caller row rather than delete/recreate: retain token hash, actor, created/absolute expiry, tenant, step-up and source/user-agent metadata; legitimate last_seen touch may advance. Do not extend expiry or recreate a concurrently revoked session.

Coordinate lock order with current login replacement and revoke paths. A concurrent password change must not accept stale current-password proof to overwrite a newer credential. Explicitly inspect login already in flight with the old hash: if the current design permits it to create a post-change session after revocation, surface that concrete race and address only the necessary credential/session commit seam or record a release-blocking unresolved finding. Do not assume serializing only ChangePassword automatically serializes every credential writer.

No schema migration should be assumed necessary. Reuse current SQL/query patterns and module boundaries; contract shape stays unchanged unless an actual new refusal is required. No reset-token, invitations, MFA, global step-up or general log-audit project.

## Test matrix

| Case | Required evidence |
| --- | --- |
| Success with caller plus another device | New password works, old password fails, other sessions disappear, caller stays usable with unchanged protected metadata/expiry, one success outcome |
| Wrong current password / invalid new password / missing or wrong CSRF | No password/session replacement; only intended failure counters/audit and ordinary session touch may change |
| Determinate DB failure after credential update or during other-session deletion | Whole credential/session mutation rolls back; original password and sessions survive; no success audit |
| Caller revoked or actor suspended before transactional validation | Refusal, no credential update and no session resurrection |
| Two competing password changes from the same credential proof | At most one accepted change; loser cannot overwrite winner or recreate revoked caller; verify via controlled synchronization, not sleeps |
| Session metadata preservation | Source IP/user-agent, active tenant, creation/expiry and step-up match accepted policy; no blank metadata regression |
| Actual API route | One successful and representative refusal/failure through `/api/v1/session/password`, retaining existing response/cookie semantics |

Use real PostgreSQL triggers/controlled transaction barriers or narrow repository fault injection confined to disposable fixtures. Trigger failure during revocation must have another-session row to fire on. Prove the failpoint executed. Do not inject arbitrary production flags. In-flight logout linearization must be explicit: a revoke committed before validation cannot be undone; a revoke after password-change commit may legitimately remove the caller. Do not promise survival regardless of concurrent logout.

A COMMIT connection error may leave its outcome unknown; atomic database state is not the same as certainty for the client. Keep that caveat and do not assert every returned error proves rollback. Success audit placement should follow successful commit; if it is not transactionally durable with the mutation, state that limit.

## Existing regressions and acceptance

Run `TestChangePasswordEndsOtherSessionsAndEnforcesPolicy` in `./internal/identity/application`, `TestStepUpAndPasswordChangeThroughHTTP` in `./internal/identity/transport/http`, and the current login-integrity replacement plus session/CSRF selected API tests. Enumerate exact new/current names from source before the final command manifest. Root runs serialized `go test -json -count=1 -p=1 -parallel=1` with finite 5m/10m scoped timeouts, private PostgreSQL 56432 and zero unintended skips; no live-workspace `go test ./...`.

Root captures baseline/source contracts before edits and preserves dirty work. Independent explicit Sol reviews transaction boundaries, current-proof checks and lock order; routine report help may use Luna only for useful disjoint work. Run focused formatting/vet/pinned lint/API build, generated SQL repeat stability only if queries change, and adjacent runtime tests justified by touched seams. Root owns app-only reload/readiness and owned private-cluster cleanup; no durable seed/migration/native restart. Demo 5432 and accounts remain untouched.

Deliver `docs/delegation/I10-04-password-change-consistency-report.md` with reproduction, final matrix, raw commands/counts, source stability, audit/commit limits and cleanup receipts under `tmp/i10-04-password-change-consistency/`. Finish after reproduced failures are fixed, matrix/adjacent tests pass, independent review resolves and app readiness/cleanup succeeds. Then move to the consolidated customer-test release decision in the companion release assessment rather than automatically opening another speculative slice.

## Final bounded concurrency decision

Astra decision during implementation: include verified-credential binding for login and removal of blind login rehash writes in this same package. These are directly necessary to the promised password-change outcome, not a new security slice. Sol identified that an old-password login can verify before ChangePassword, wait on the actor lock and create a new session after revocation commits; an optional pre-transaction SetPassword rehash can also overwrite the newer password. Controlled reproduction is required before claiming either case verified.

Apply the same actor -> credential lock order to every login session creation, whether or not a previous cookie is supplied. Before inserting/replacing a session, compare the current locked credential hash against the hash actually verified, and recheck relevant actor/lockout eligibility. A stale proof must fail without creating/replacing sessions; use the existing safe credential refusal rather than a new retry protocol. Login attempts that committed before the password change are legitimately serialized before it and their other sessions must then be revoked by that change.

Remove the blind optional rehash SetPassword operation before this transaction. Compute an upgraded hash outside locks, then apply it only inside the credential-validated transaction (or equivalently proved CAS with correct transaction binding), atomically with the intended session operation. Do not use an API that clears unrelated credential policy fields inadvertently for a mere rehash. Concurrent valid logins after one rehash may encounter a changed proof and require a fresh login; do not silently reinterpret stale hashes as valid or launch an automatic unbounded reauthentication loop.

Add one deterministic old-hash login vs password-change ordering proof and its optional-rehash variant: hold the relevant barrier, commit password change first, resume login, and prove the changed hash remains, old-password session creation/replacement does not occur and no caller session is resurrected. Include normal login/no-previous-cookie, replacement and rehash positive controls; reuse existing replacement rollback tests. Independent Sol reviews the shared lock order and all session-creation callers. Root broadens only these directly touched login/session regressions.

Keep the claim narrow: credential/session mutation atomicity and stale verified-password exclusion at the commit seam. Existing pre-transaction RegisterSuccess/counter updates and nontransactional audit are not thereby fully atomic; disclose any remaining behavior without presenting it as credential overwrite or full authentication concurrency certification. If a residual can directly change password/session authority, it cannot be dismissed as bookkeeping. No general StepUp, reset/invitation or outage-policy redesign is authorized by this amendment. Close this one consistency package, then proceed to the agreed controlled-customer-test release checkpoint.
