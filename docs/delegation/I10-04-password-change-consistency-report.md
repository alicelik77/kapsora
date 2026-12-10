# I10-04: password-change and login consistency

**COMPLETE LOCALLY (2026-10-17).** The final three-scope campaign passed 49 top-level / 157 including-subtest tests with zero failures or skips. The frozen 1,388-file source inventory had zero source or inventory drift; app-only reload and private test-database cleanup passed. WP-I10-04 remains ACTIVE. Next is the consolidated [controlled customer-test release assessment](I10-04-controlled-customer-test-release-assessment.md), with preparation in the [customer test guide](../runbooks/customer-test-guide.md).

## Reproduced inconsistency and bounded correction

The baseline actual-router probes failed as expected: caller session metadata was not preserved, and injected failures during other-session deletion or caller restoration left password/session state inconsistent. The baseline selected two top-level tests with no skips; the metadata test failed, and the storage-fault test's two deletion/insertion subcases failed. This is historical reproduction evidence, separate from final acceptance.

The correction moves password mutation and revocation of other sessions into one PostgreSQL transaction while preserving the caller's existing session row. It validates the caller and actor state with the credential proof used for the operation, so a revoked or suspended caller is not recreated. Login session creation is bound to the credential hash actually verified; a stale proof cannot create or replace a session after a concurrent password change. Optional hash upgrade is applied only within the validated transaction and preserves credential policy fields such as `must_change_password`.

The change is limited to six files: three new and three modified. It adds no public contract, schema, or migration change. Existing login and password response shapes remain in use.

## Evidence recorded so far

| Evidence | Result |
| --- | --- |
| Baseline actual-router reproduction | Two top-level probes selected; metadata preservation failed, and the deletion plus insertion fault subcases failed. No skips. |
| Focused application race and policy checks | Four selected tests passed (4 top-level / 6 including subtests): stale old-password login after password change, competing password changes, optional rehash preserving password-change policy, and caller/actor revalidation. This receipt predates final acceptance. |
| Focused password API checks | Three selected tests passed (3 top-level / 8 including subtests), zero skips. This is historical focused evidence, not the final composed API scope. |
| Identity application selection | 15 selected tests passed (15 top-level / 19 including subtests), zero skips. |
| Final acceptance matrix | Identity application 15/19, identity HTTP 15/61, authenticated API 19/77 (top-level / including subtests); total **49/157**, zero failures/skips. The final selection reconciled all 11 required names (7 new, 4 existing) and passed. Earlier partial runs are historical and are not added to this total. |
| Static checks | 126 Go files formatted; vet, pinned lint, API build, all command builds, and diff check passed. The first lint attempt found two `errorlint` comparison findings; those comparisons were corrected and the pinned lint rerun reported zero issues. |
| Generated outputs | No frontend, API-contract, or SQLC generation rerun was needed: the six-path change manifest contains only identity application/PostgreSQL and API implementation/test files, with no SQLC query-source, schema, or web-contract changes. |
| Source freeze | Final maintained-source inventory: **1,388 files**, with zero source drift and zero inventory drift. |
| Runtime and cleanup | App-only reload at 08:22:24Z found API, Admin, Provider and Member healthy with owned listeners and unchanged native processes; no seed or migration ran. Private PostgreSQL 56432 stopped at 08:21:50Z after confirming zero other clients, zero remaining test databases and no test listener; API/Admin and UI readiness were 200, durable PostgreSQL 5432 remained listening. Manual UI was not run. |

The serialized test runner was `./tmp/Run-I10PasswordConsistencyTests.ps1`; it uses `go test -json -count=1 -p=1 -parallel=1 -timeout=10m` with anchored test selections. Static and closeout commands were `./tmp/Static-I10PasswordConsistency.ps1` and `./tmp/Close-I10PasswordConsistency.ps1`; final verification orchestration was `./tmp/Verify-I10PasswordConsistency.ps1`. Exact `-run` expressions and results are retained under `tmp/i10-04-password-change-consistency/`: `identity-application.jsonl`, `identity-http.jsonl`, `authenticated-api.jsonl`, `static-receipt.json`, `receipt.json`, `reload.json`, and `cleanup.json`. Baseline reproduction and historical focused runs are retained there separately.

## Transaction and evidence limits

The password and session-row changes are atomic at the database transaction boundary. The success audit is outside that transaction and is not claimed as transactionally durable with the password/session mutation. Login failure counters and `RegisterSuccess` bookkeeping remain before session creation's transaction; this report does not claim complete atomicity for those bookkeeping effects.

A database connection failure during COMMIT can leave the caller unable to know whether the transaction committed. Atomic database state does not prove that every returned error means rollback. Independent Sol review found no blocker after fixes to rehash-field handling, fresh-clock evaluation, and locked-until validation. Login counters remain pre-transaction bookkeeping; this is not a claim that counter updates and session creation are fully atomic.

## Scope and remaining claims

This report covers the reproduced password/session consistency defect, transaction rollback, preservation of the caller row and metadata, and exclusion of stale verified-password login proofs. It does not claim full repository CI, external customer testing, manual UI acceptance, production deployment, or broader authentication certification. Keep the next step bounded to the agreed customer-test release checkpoint; WP-I10-04 remains ACTIVE.
