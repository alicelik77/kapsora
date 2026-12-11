# I10-04 claim authority report

Date: 2026-10-15. Status: COMPLETE LOCALLY for the finite nine-read, eleven-command, ten-receipt claim-authority package. Master WP-I10-04 remains ACTIVE.

Planning: Astra. Native implementation and independent authenticated review: separate Sol agents. Mock implementation: Sol. Integration, caller audit, test/service lifecycle and final acceptance: root.

## Scope and reproduced finding

The [accepted plan](I10-04-claim-authority-plan.md) covers nine read routes, eleven command routes and ten stored receipt codes. Both claim creation routes share one code. The scope includes provider earnings, source-driven creation, medical/financial review and adjustments across the shared claim model.

The authenticated pre-fix test gave its reader claim.read for provider A and unrelated claim.create for B. Reading B's claim returned HTTP 200 with the claim's financial identity/lines instead of the expected 404. Evidence: `tmp/i10-04-claim-authority/initial-red.txt`. All records and identities are disposable fixtures.

## Implementation and compatibility

Selected claim operations use their own permission's tenant/organization provenance. Pending medical and financial decisions require the exact locked pre-command stage's provider authority. Command responses retain their command authority rather than acquiring claim.read. Adjustment response readiness uses financial-review authority; its public read endpoint retains claim.read.

A separate private ClaimAuthority envelope records the original command and review stage. Replay validates persisted claim identity, stored body, route and current permission after any idempotency lock wait. Clinical identity metadata must agree with that persisted resource, and original sensitivity/purpose protections remain. Adjustment responses also bind the immutable adjustment and readiness parent; they return the stored response without recomputing totals or repeating effects.

AUTO_ADJUDICATED compatibility retains both existing reviewer possibilities, choosing a provider-authorized medical candidate before financial, with approve further constrained by recognized required policy roles. This is a scoped interpretation of existing code and policy, not a newly established institution rule. A financial-only actor on a pending medical record now receives a non-disclosing refusal; the previous stage-mismatch expectation would expose an unauthorized resource.

Legacy review and source-create successes without original provenance fail closed. Fixed-command receipts may recover immutable claim identity; clinical responses still require their existing trusted clinical metadata. Legacy adjustments must bind their immutable adjustment-parent relation. No receipts are deleted or regenerated.

The authenticated sensitive-create test also reproduced a valid-purpose 428: CreateClaim validated the supplied access request but discarded it when projecting the response. Create, submit and line-decision commands now honor their explicit purpose/FinancialOnly input. Fixed authoring commands retain their established financial fallback, and source creation remains financial-only. The new native access-request regression and authenticated sensitive receipt tests pass.

Controlled seed helpers attach claim provenance only to explicitly named permissions. The dedicated health-case fixture now names claim read/create/cancel. Booking and billing callers retain their explicit tenant/source/transaction contracts. No durable seed or migration is run. See `tmp/i10-04-claim-authority/trusted-caller-audit.txt` for the regression mapping.

## Verification

The independent authenticated matrix passes 19 top-level / 33 including-subtest cases, including separate-tenant and keyset-page controls. All ten successful receipt codes (both creation routes, adjustment and reversal) retain the same operation for provider B while A is revoked, reject the cached success, and return exact bytes/status/ETag after A is restored. Medical-to-financial advancement retains original medical receipt authority. Real PostgreSQL lock-wait, current-session, source association mutation, private/clinical metadata tamper and explicit legacy branches are exercised. Effects include claim/version/decision/adjustment rows plus workflow, authorization, ledger/reservation, business audit, successful clinical access and outbox counts.

AUTO provider/stage selection has authenticated controls; role-policy conditions and trusted workers have native application controls. Discharged inpatient source creation is covered by the existing native source/allocation regressions, not a separately built authenticated inpatient fixture.

The acceptance receipt records an initial full run of 435 passing top-level tests and one failure in the existing `TestEarningsStopOfferingAnAllocatedClaim` fixture: its reader lacked its own TENANT `claim.read` entry in `PermissionScopes`. Only that test helper was corrected. The targeted correction and the new legacy clinical-receipt test both pass. The composed result is 437 unique top-level passes / 649 including subtests, with zero outstanding failures or skips. This is a composed full run plus targeted test-only correction and supplement, not a single rerun with every test green. The original full run had 268 Go files unchanged; afterward one existing test was modified and one supplemental test was added. Production source remained unchanged. Supplemental vet and pinned lint passed.

Mock parity is 49 tests across four files/suites. The package owner confirmed API-client typecheck, lint and Prettier exit 0 in the prior work; the separate final mock evidence logs are documented in `tmp/i10-04-claim-authority/final-mock-receipt.json`, which reports the observed log contents without asserting absent exit codes. The static receipt records 199 Go files formatted, API build/vet/pinned lint passing, 194 contract files unchanged and no generation. The mock does not model durable receipt locking/metadata, worker transactions or approval-policy evaluation; native acceptance covers the stated route/receipt matrix. No manual screen review is included.

The supplemental legacy clinical test removes only `claim` from an otherwise valid clinical receipt: exact replay with purpose succeeds, missing purpose returns 428, and missing clinical metadata returns 403. All three refusal/success paths preserve business and clinical effects as expected. Evidence and source hashes are in `tmp/i10-04-claim-authority/`.

App-only reload at 2026-10-15T18:20:38Z found API, Admin, Provider and Member healthy; app listener ownership was verified and native-service PIDs were unchanged. No seed or migration ran. Cleanup at 18:21:11Z stopped only test port 56432 after confirming zero other clients and zero fixture databases; API/UI remained 200 and durable PostgreSQL 5432 remained alive. No manual screens were run. Receipts: `acceptance-receipt.json`, `static-receipt.json`, `reload.json` and `cleanup.json` in `tmp/i10-04-claim-authority/`.

## Remaining work

The finite claim package is complete locally; it does not complete WP-I10-04. The subsequent [request/authorization authority package](I10-04-request-authorization-authority-report.md) is now COMPLETE LOCALLY for 25 routes and fourteen existing receipt codes, including the bounded booking-withdrawal delegation correction; its composed acceptance is documented in that report. The next documented candidate is the [ordinary document and link authority plan](I10-04-document-link-authority-plan.md), which is PLANNED ONLY. Access-log and report-type inference, wider threat review, external integration and institutional acceptance remain open. Historical scan results remain as previously reported; scanners were not rerun for these claim changes. No full repository CI, production acceptance, live bank action, deployment, commit or push is claimed.
