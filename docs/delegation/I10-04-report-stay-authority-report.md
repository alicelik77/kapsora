# I10-04 medical report and inpatient stay authority report

Date: 2026-10-15. Status: COMPLETE locally; independent review, integrated verification, app reload and disposable-service cleanup passed.

Planning: Astra. Native implementation and independent authenticated review: separate Sol agents. Mock implementation: Sol. Integration, caller audit, test/service lifecycle and final acceptance: root.

## Scope and reproduced finding

The [accepted plan](I10-04-report-stay-authority-plan.md) covers six reads, thirteen command routes, twelve receipt command codes and the medical-report transition inside a work-item claim. It preserves the previously completed case and clinical authority controls.

An authenticated pre-fix request proved the report-read scope borrowing: `health.case.read` for provider A plus unrelated report-management and clinical grants for provider B returned B's report with a clinical sentinel (HTTP 200 instead of 404). The isolated test evidence is `tmp/i10-04-report-stay-authority/initial-red.txt`. All identities and records in that reproduction are disposable fixtures.

## Implementation

Each selected operation uses only its named permission's valid tenant/organization scopes. Report manage and review remain separate; command responses do not acquire an additional case-read requirement. Create/patch check the resolved provider and the source/current report as applicable. Stay admission applies case-management scope in both payer-policy branches and its parent-case lookup. The report hook rejects an inaccessible report inside the work-item transaction and maps that refusal to a non-disclosing work-item 404.

Successful stored responses recheck current authority after the idempotency lock wait. Report receipts require trusted original provider metadata and current authority over both original and current providers, allowing legitimate provider changes. Legacy report successes without trusted original provenance fail closed. Immutable stay ownership can be recovered for legacy financial responses. Existing clinical/sensitive-purpose checks and exact authorized replay bytes remain required. Replays must not repeat lifecycle, funding or policy effects.

Trusted seed helpers now attach report permission provenance only when the permission is explicitly requested; the dedicated report-scope fixture explicitly names its read/manage/clinical operations. No durable seed is run. Scheduled expiry and stay decision workers retain their separate tenant/system contracts.

The report and stay mocks use the same operation-specific provider boundary and preserve exact, bound PERSON clinical grants separately. Root review corrected the correction-source error to the native generic 422 response. Focused existing M5 and new authority tests pass 40/40, with API-client typecheck, scoped ESLint and Prettier checks passing. The pre-existing workflow mock does not emulate the report claim hook; durable replay and the activated payer callback are also native-only acceptance paths. These mock gaps are explicit and are not counted as frontend proof of those paths.

## Verification and lifecycle

Independent authenticated acceptance passed eight new tests plus a separately owned second-tenant test. They exercise all six reads, all thirteen fresh command routes and all twelve actual successful receipt codes (approve/reject both covered). Receipt negatives retain the same operation permission for provider B while revoking A, so they prove provider isolation rather than only permission absence. Financial and clinical responses, byte/ETag-exact restoration, trusted metadata mismatch, A-only/B-only/A+B transfer, explicit legacy handling and a real PostgreSQL idempotency lock wait are covered. Snapshots check business/access/workflow/request/authorization/ledger/reservation/outbox effects.

The work-item test proves the queue is accessible before checking report-specific refusal and rollback; no-review and non-report claims remain valid no-ops for the health hook. Initial test-fixture mistakes in body shape and queue/app eligibility were corrected before the final green run. Existing native own-file tests retain their rollback and alternate-reviewer controls. Additional native tests prove cross-provider correction supersession and active admission-payer parent-case scope. General malformed-provenance cases use the shared helper and prior case tests. These layers are deliberately distinguished from independent authenticated route coverage.

228 top-level / 342 including-subtest Go cases passed with zero failures or skipped tests. The full affected run held 153 Go files unchanged. Mock tests passed 40/40; API-client typecheck, scoped ESLint/Prettier, Go formatting/vet/pinned lint and API build passed. All 193 contract/generated input and output files were unchanged; no generation ran. Counts overlap earlier packages and must not be added as unique tests. This is scoped local verification, not full repository CI.

App-only reload at 16:20:56Z verified API/Admin/Provider/Member and owned listeners without seed, migration or native-service restart. Cleanup at 16:21:25Z confirmed zero other clients and fixture databases before stopping only private PostgreSQL 56432. API/UI returned 200; durable PostgreSQL 5432 remains running. Entry: http://127.0.0.1:5181/. Evidence: tmp/i10-04-report-stay-authority/.

## Remaining work

This finite package does not complete WP-I10-04. Astra's [next claim authority plan](I10-04-claim-authority-plan.md) covers nine reads, eleven command routes and ten receipt codes across source creation, stage-specific review, adjustments and stored responses. Its review receipts need trusted original-stage provenance; current claim status or a union of medical/financial permissions cannot substitute for that evidence. That package is planned, not implemented here.

Request/authorization provider provenance, ordinary document/link ownership, access-log and report-type inference, wider threat review, external integration and institution acceptance remain separately tracked. Manual screen review stays deferred to the user's requested session. No production acceptance, full repository CI, live bank action, deployment, commit or push is claimed.
