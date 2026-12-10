# I10-04 claim authority plan

Date: 2026-10-15. Planning owner: Astra. Integration owner: root.
Status: COMPLETE LOCALLY (2026-10-15). The finite claim-authority package is implemented and accepted with authenticated/native, mock, static, and application-lifecycle evidence recorded in the [closeout report](I10-04-claim-authority-report.md). The preceding [report/stay package](I10-04-report-stay-authority-report.md) remains locally complete. This package does not complete master WP-I10-04.

## Finite package

Complete claim base authority across nine read routes, eleven command routes and ten receipt command codes, including source-driven creation, stage-specific review, adjustments and provider earnings. Keep the completed clinical, case, report/stay and authorization-lineage protections intact. The inventory applies to health, lodging and reimbursement claims wherever those claims use these shared routes.

No institution-policy changes, role grants, public API changes, migrations, durable seed, financial action, deployment, commit or push are proposed. Root owns test database/service lifecycle and serializes PostgreSQL acceptance. Do not start this implementation while the preceding source freeze is active. Manual screens remain a separately scheduled activity.

## Source findings and settled boundaries

- `internal/claim/application/ports.go:scopeOf` unions flattened `rc.Scopes`; `service.go:checkProviderScope` depends on it. Every interactive claim read/lock, earnings provider check and case-source query still uses that broad boundary. This is source evidence, not an authenticated vulnerability claim.
- `db/queries/claim.sql` already accepts nullable `scope_ids` for claim list/detail/lock. The claim's own non-null `provider_organization_id` owns the claim. `DraftInput` and `UpdateClaimDraft` do not change provider/person/enrollment/program. They can change some case/source associations. Do not infer immutable original case association from today's claim.
- `db/queries/claim_source.sql` filters the parent case provider before pagination and requires the linked request/provider and inpatient-stay/provider relationship already encoded there. Preserve those established matching rules, diagnosis/report ambiguity checks and server-derived line associations. Source authority is `claim.create`, not `health.case.read`.
- Only `DecideLines` currently derives its required stage from the locked status. `Approve`, `Reject` and `Return` accept either review grant; `stageOf(rc)` prefers MEDICAL merely because that grant exists. All four must participate in the new explicit stage/permission decision. `advanceStage` can move a medical line-decision result to PENDING_FINANCIAL before its response is projected.
- `cmd/api/main.go` wraps nine claim codes with `idempotentClinical`; its current review permission expression is an OR. `claim.adjust` uses raw idempotency and returns `{adjustment, readiness}`, not a claim projection. It needs a dedicated resource-aware gate.
- `projectionFor` records trusted clinical identity/sensitivity in `ClinicalAuthority`; source creation records FINANCIAL metadata explicitly. Neither captures the original command stage. The private JSON envelope in `system.idempotency_record.response_body` already supports optional metadata and stores the response bytes separately. No database column or OpenAPI change is needed for the proposed extension.
- `CreateAdjustment` commits the adjustment, then calls public `InvoiceReadiness` in a second transaction. A mechanical replacement with `claim.read` would impose a new read prerequisite after the financial command committed. Split its internal response-read path explicitly.

## Exact route and receipt inventory

All paths have `/api/v1` prefix. The trailing slash on the collection is router syntax, not an extra operation.

| Method and route | Application entry point | Base permission/resource | Receipt code |
| --- | --- | --- | --- |
| GET `/claims` | `ListClaims` | `claim.read`, claim provider, filter before pagination | none |
| GET `/claims/{claimId}` | `GetClaim` | `claim.read`, claim provider | none |
| GET `/claims/{claimId}/versions` | `ListVersions` | `claim.read`, parent claim provider | none |
| GET `/claims/{claimId}/versions/{versionNo}` | `GetVersion` | `claim.read`, parent claim provider | none |
| GET `/claims/{claimId}/invoice-readiness` | `InvoiceReadiness` | `claim.read`, claim provider | none |
| GET `/claims/{claimId}/adjustments` | `ListAdjustments` | `claim.read`, parent claim provider | none |
| GET `/providers/{providerId}/earnings` | `ProviderEarnings` | `claim.read`, requested provider | none |
| GET `/claims/case-sources` | `ListCaseSources` | `claim.create`, case provider, filter before pagination | none |
| GET `/claims/case-sources/{caseId}` | `GetCaseSource` | `claim.create`, case provider | none |
| POST `/claims` | `CreateClaim` | `claim.create`, requested provider | `claim.create` |
| POST `/claims/case-sources/{caseId}` | `CreateFromCase` | `claim.create`, locked source case and resolved provider | `claim.create` |
| PATCH `/claims/{claimId}` | `PatchDraft` | `claim.create`, claim provider | `claim.update` |
| PUT `/claims/{claimId}/lines` | `PutLines` | `claim.create`, claim provider; preserve existing clinical-authoring condition | `claim.lines.put` |
| POST `/claims/{claimId}/submit` | `Submit` | `claim.submit`, claim provider | `claim.submit` |
| POST `/claims/{claimId}/line-decisions` | `DecideLines` | exact selected review permission, claim provider | `claim.lines.decide` |
| POST `/claims/{claimId}/approve` | `Approve` | exact selected review permission, claim provider; existing approval policy | `claim.approve` |
| POST `/claims/{claimId}/reject` | `Reject` | exact selected review permission, claim provider | `claim.reject` |
| POST `/claims/{claimId}/return` | `Return` | exact selected review permission, claim provider | `claim.return` |
| POST `/claims/{claimId}/cancel` | `Cancel` | `claim.cancel`, claim provider | `claim.cancel` |
| POST `/claims/{claimId}/adjustments` | `CreateAdjustment` | `claim.financial.review`, claim provider; ordinary adjustment and reversal | `claim.adjust` |

The two creation routes intentionally share a code; request-path hashing distinguishes them. Both need independent fresh/replay acceptance. Review route-level `requireReview` can remain an initial eligibility check, but it is never sufficient resource authority.

## Permission-specific implementation contract

1. Add a claim-local permission-to-provider-scope helper with the completed health helper's semantics: require `rc.Has(permission)` and matching `PermissionScopes[permission]`; valid TENANT with no ID grants tenant-wide access, otherwise union valid nonzero ORGANIZATION IDs for that permission. Missing provenance, PERSON-only, malformed TENANT and zero/invalid organization values grant no provider access. A malformed/unrelated grant must not veto another valid grant. Preserve identity resolution's app eligibility and AppAny behavior. Never fall back from missing provenance to flattened scopes.
2. Apply the named scope to list/detail/lock and child-parent checks before lifecycle, row-version, readiness or linkage disclosure. Existing foreign-ID not-found responses remain non-disclosing; create/earnings provider refusals keep their established error class. No successful response or clinical-access record may precede the base check.
3. Carry an already selected command permission/scope through `reload`, projection and internal adjustment-readiness helpers. Create-only, submit-only, cancel-only and review-only financial callers must not acquire `claim.read`. The public readiness route does require read. In particular a medical decision's reload after advancement must use its original medical authority, not infer financial authority from the resulting status.
4. Preserve clinical/sensitive-purpose evaluation against the actual claim provider/person and original response sensitivity. Do not replace those grants with base permission checks or introduce new clinical-read prerequisites on existing financial command paths. Keep source endpoints' explicit financial allowlist.
5. Preserve authorization lineage at create, patch, submit, cancel and review; frozen versions; own-file refusals; pricing/rules; report coverage; inpatient allocation and consumption; hold release; exact-decimal totals; source uniqueness; correction undo; outbox and audit effects. Existing transaction-local consequences on a previously authorized claim remain trusted consequences, not fresh interactive permission requests.

## Exact review authority, including AUTO_ADJUDICATED

For PENDING_MEDICAL choose MEDICAL / `claim.medical.review`; for PENDING_FINANCIAL choose FINANCIAL / `claim.financial.review`, from the locked pre-command row. Apply this to all four review commands. A medical(A)+financial(B) caller cannot review medical-stage B, and the inverse must also fail. Never build a union of the two provider scopes and treat it as sufficient authorization. Decision rows and review-comment columns must use the selected stage, not `stageOf(rc)`.

A viable lock strategy without SQL/schema changes is a private tenant-scoped `LockClaim(..., Scope{})`, immediately followed by exact status-selected permission/provider validation before exposing or processing the row. This is authority discovery, not authority to disclose: the helper must return only an authorized record/selection or a non-disclosing refusal. An optional preliminary review-scope filter must still be followed by the exact stage check. Test missing permission/provenance, provider mismatch and wrong stage separately. Preserve an established stage-mismatch response only where it cannot expose a claim outside the selected provider authority; do not use lifecycle errors as an existence oracle.

`AUTO_ADJUDICATED` requires an explicit bounded compatibility rule. The domain transition table currently admits approve/reject/return there, `StageFor` deliberately returns no pending stage, and existing `stageOf` chooses MEDICAL first when both grants exist. [WP-I5-04](WP-I5-04-health-claim.md), sections 2.2-2.3, permits automatic adjudication and makes the approval policy's required roles determine which stage can finish; it does not declare AUTO_ADJUDICATED exclusively medical or financial. Existing approval policy code allows either reviewer when no required role codes are present.

Therefore preserve both existing reviewer possibilities for AUTO_ADJUDICATED, but select one provider-authorized candidate deterministically: MEDICAL before FINANCIAL among eligible candidates. For approve, intersect those candidates with the existing policy's recognized required stage roles when a role list exists; an unknown required role is not an authorization grant. Run existing approval amount/policy checks, never loosen them. Reject/return retain their existing business rules; do not add approval policy to them. Record this chosen stage/permission as the command's provenance. This is a scoped compatibility interpretation of existing code/docs, not an institution decision that AUTO is always medical. Independent review must verify its controls. If another authoritative policy/test requires a different AUTO contract, report the conflict and settle it before implementing that branch rather than silently changing eligibility.

For pending-stage approve, a policy role cannot supply provider authority from the other stage: exact current-stage authority remains mandatory, then approval policy must be satisfied by the applicable authorized stage. This intentionally closes cross-stage scope borrowing; it must not change policy configuration. Preserve medical-before-financial routing, and include a test that completing medical lines and advancing the stage does not require the originating caller to hold financial scope.

## Trusted original-stage receipt design

Use a separate optional private `ClaimAuthority` sibling in the idempotency stored envelope and `StoredResult`, leaving `ClinicalAuthority` version 1 and existing case/report/stay/invoice gates intact. A separate context slot/recorder avoids the current `projectionFor` call overwriting review provenance during response reload. This is a small generic storage seam plus claim-owned validation, not a public response extension.

Recommended fields: private metadata version, command code, claim ID, person ID, provider organization ID; for review commands, original status, selected review stage and exact permission; for source creation, original source case ID; for adjustment, created adjustment ID. Fixed-permission commands derive expected permission from a closed command-code mapping. Review metadata must match the closed stage/permission mapping and an allowed original status/command combination. Zero IDs, unknown versions/codes/stages or inconsistent combinations fail closed. Do not accept metadata from request JSON or headers.

Capture the authorized pre-command row/selection under its lock into local variables; publish metadata only for a successful application result. For line decisions capture BEFORE `advanceStage`; for approve/reject/return capture BEFORE status/version change. Record after the successful transaction returns where practical, so failed transactions cannot masquerade as trusted success. Store clinical metadata independently. For creation use the newly persisted claim identity; for source creation additionally capture the source case actually locked. For adjustment use the written adjustment identity and locked parent claim. A same-response projection/reload must not replace the original selected stage.

The existing envelope's JSON serialization, copying into `StoredResult`, context-slot creation and `complete` persistence need to carry the new optional field. Deep-copy pointer fields just as existing metadata does. Unknown/missing metadata must never be promoted by decoding zero values as tenant authority. No migration, new table, regenerated API type or public header is necessary. Metadata is trusted only because application code derives it and middleware persists it with the exact response, never because its fields merely resemble a response body.

Replay order:

1. After the actual idempotency lock wait, refresh current authenticated session/app context through the existing current-context resolver. Keep the initial review OR only as coarse eligibility; the body-aware successful-replay gate must refresh and enforce the exact metadata permission.
2. Validate private provenance, command/route/body identity, and tenant-scoped current persisted identity. Require nonzero claim provider/person and agreement with trusted metadata; the selected route claim ID must equal the stored claim ID. For create recover claim identity from the stored response, not the submitted provider. For source create bind the route case ID to original source metadata; do not require today's mutable case association to equal the original source.
3. Apply today's scopes for the original exact permission to the claim provider. Never infer review authority from current status, final response status, current version, latest line decision, actor roles, request payload or either-review OR. A medical receipt remains medical after advancement, return/resubmit, approval or invoicing; it does not acquire a new financial prerequisite. A financial receipt cannot become medical because a later workflow returns the claim.
4. Preserve the existing clinical receipt gate for all nine claim-shape codes, including financial/clinical projection binding, sensitive scope and purpose validation. Do not rerun current business lifecycle, If-Match, own-file processing, approval policy, consumption, pricing, outbox or adjustment logic on replay.
5. `claim.adjust` uses current `claim.financial.review` plus an adjustment-aware response gate: validate `adjustment.id`, `adjustment.claimId` and `readiness.claimId` agree with route/metadata, and load the immutable adjustment under that tenant/claim to bind the stored receipt. Do not parse this result as a clinical claim or require `claim.read` to replay its original financial totals. Never recompute and replace the stored readiness on replay.

Keep exact original body bytes, status and ETag/other existing replay headers. Denied successful replay exposes none of the stored success and produces no business, clinical-access, workflow, authorization, ledger or outbox effect. Existing IAM denial audit remains allowed. Preserve existing unsuccessful cached-outcome behavior; do not reinterpret an old failure as a successful command.

### Legacy compatibility

- Successful review receipts without trusted original stage/permission metadata fail closed, including FINANCIAL bodies. Existing audit metadata is inconsistent across commands and latest decisions/current state cannot recover the original authority; no heuristic fallback is accepted.
- For fixed-permission claim-shape receipts without the new claim metadata, recover immutable claim provider/person from the tenant-scoped persisted claim, bind route and stored body ID, and validate any existing clinical metadata against it. Existing legacy clinical failures lacking original sensitivity metadata stay denied; fixed-command FINANCIAL receipts can remain replayable with current exact operation authority.
- Legacy source-create successes lacking trusted original source-case provenance fail closed unless the implementation demonstrates an existing immutable server record binding that original route to the created claim. Today's mutable `CaseID` and caller payload are insufficient. It is acceptable to deny this legacy subtype rather than invent provenance.
- Legacy adjustment successes can recover fixed financial-review authority from the immutable stored adjustment-to-claim relationship and current immutable claim provider/person, with route/body/readiness IDs all checked. Any failed lookup, mismatched identity or ambiguous shape denies.
- Do not invalidate, delete or regenerate receipts to make tests pass. Unknown future metadata versions fail closed locally. Idempotency TTL/expiry and exact-byte semantics stay unchanged.

## Complete caller audit and trusted contracts

| Caller group | Entry points/shared paths | Contract to retain |
| --- | --- | --- |
| Claim HTTP handlers | All twenty routes above in `claim.go`, `source.go`, `adjustment.go` | Interactive permission-specific boundaries and receipt gates. No synthetic grants. |
| Command internals | `reload`; `CreateAdjustment` -> readiness; `CreateClaim`/`CreateFromCase` -> `createDraft`; `DecideLines` -> `advanceStage` | Explicit already selected authority through reload; private readiness read uses financial-review authority for adjustment response. `advanceStage` tenant re-lock is a same-transaction consequence after authorized medical work. |
| Booking outbox worker | `cmd/worker/main.go` registers `HandleBookingCheckedOut`, `HandleBookingNoShowConfirmed`, `HandleBookingCancelled`; `lodging.go` -> `raiseBookingClaim` -> `writeBookingClaim`/`createSourceClaim` | Tenant from delivery, source locked and validated, actorless `systemContext`, event/source uniqueness. No interactive permission provenance exists or should be fabricated. Free cancellation creates nothing. |
| Reimbursement integration | `billing/infrastructure/gateway/gateway.go` -> `RaiseReimbursementClaim` -> `createSourceClaim` | Explicit tenant/actor/transaction and validated reimbursement input; preserve caller authorization and financial decision contract. It does not call interactive `CreateClaim`. |
| Invoice lifecycle | Same billing gateway -> `MarkInvoiced`, `ReleaseFromInvoice`; called from billing submit/cancel and batch review paths | Caller-authorized invoice/batch transaction; tenant/actor/claim sets explicit. Preserve atomic status transition/release; do not require claim grants. |
| Invoice/batch adjustments | Same gateway -> `CutAcrossClaims`, `ReverseInvoiceCuts`, `CloseUnpaid`, `ReopenUnpaid`, `CutReasonCodes`; `claimForAdjustment` and `publishAdjustedRow` | Trusted invoice/batch delegation, tenant-scoped locking and exact splits/reversal. These bypass interactive `CreateAdjustment` intentionally. Do not retrofit its new gate onto them. |
| Batch classification | `billing/infrastructure/gateway/batch_grouping.go` -> `ResolveBatchGrouping`, invoked by batch candidates/eligibility | Explicit tenant/provider/claim-version references; retain provider equality, health-source grouping and lock order. No interactive scope helper is needed. |
| Claim outbound adapters | `claim/infrastructure/gateway/gateway.go`, report coverage, authorization consumption/release/undo, inpatient allocation, work-item raise, policy resolve, `notifyDecided` | Same established application transaction and explicit lineage/provider inputs. No grant injection or authority weakening in health/request/authorization/billing adapters. |
| Controlled seed/test construction | `cmd/seed/businessbilling.go` calls `ProviderEarnings`, `CreateClaim`, `Submit`; `healthcasescope.go` calls `GetClaim`, `ListClaims`, `CreateClaim`, `Cancel`; existing test fixtures call application APIs directly | If helpers need provenance, attach only explicitly requested permissions to controlled identities. Update fixture construction rather than weakening runtime checks. Do not run durable seed. |

These are the non-test source call sites found by repository search. Implementer/reviewer must repeat the search after refactoring and account for each remaining `scopeOf`, `Scope{}`, `stageOf`, `holdsStage`, `reload` and readiness caller. Tenant-only worker/internal contracts are not external route authorization. No general workflow/work-item receipt authority or broader billing authority certification is included.

## Authenticated acceptance and regression evidence

Root provides a disposable native test instance and serializes all database execution. Use actual authenticated identities, provider A/B, a second tenant, standard/sensitive cases, valid outpatient/inpatient sources, and claims in all relevant states. Use private fixtures, never retained-demo mutation.

- First capture an authenticated RED scope-borrowing reproduction with a valid operation grant for A and unrelated grants for B. Save response and unchanged-effect evidence; source inspection alone is not a reproduced finding.
- Cover all nine reads and eleven fresh commands. Read(A)+create/review/clinical(B) cannot see B claim/version/adjustment/readiness/earnings; create(A)+read/health-case(B) cannot see or use B sources or create/change B claims; submit/cancel scope cannot borrow create/read. Test explicit provider/case/person filters, keyset boundary contamination, foreign version/source IDs, and cross-tenant IDs.
- For every review command, test medical(A)+financial(B) against medical B and financial(A)+medical(B) against financial B. Use valid inputs/ETags/lifecycle so rejection proves authority. Assert no decision/comment/version/status, workflow, audit, hold, consumption or outbox changes. Test same-provider correct stage, both grants, missing provenance, and own-file refusal independently.
- Exercise AUTO_ADJUDICATED approve/reject/return with medical-only, financial-only, both eligible (MEDICAL priority), medical-out-of-scope plus financial-in-scope, no eligible stage, and role-restricted/unknown-role approval policy. Document the compatibility interpretation above; do not call it a newly approved institution policy.
- Positive base controls: tenant/AppAny with unrelated scopes, multiple organizations for one permission, valid grant alongside malformed unrelated grant; create-only/submit-only/cancel-only/review-only FINANCIAL responses; source creation without health-case read; both outpatient and discharged-stay source paths. Reject permission presence without provenance, PERSON-only, zero organization, malformed TENANT and cross-app borrowing.
- For all ten stored codes and both creation routes, capture a real successful receipt, reassign its exact operation scope A to B while retaining unrelated A authority, deny replay without effects, then restore A and require original bytes/status/ETag with one original effect. Cover adjustment and reversal separately, financial and clinical claim receipts, sensitive purpose revocation, active app/session revocation and a real idempotency lock wait during which authority changes.
- Original-stage proof: medical line decision advances to financial; financial-only current authority cannot replay it, restored medical-only authority can replay its exact original result. Also replay original approve/reject/return after their state/version change, and receipts after subsequent return/resubmit or invoicing. Dual-role original commands must preserve their selected provenance even if grant priority later changes.
- Corrupt private metadata version, command, claim/provider/person, original status, selected stage/permission, source case and adjustment ID independently. Test route/body/adjustment/readiness mismatch and every explicit legacy branch. Verify failure cannot leak the cached clinical or financial sentinel.
- Preserve authorization-lineage write/submit regressions, clinical-authority/sponsor-HR scans, report coverage, inpatient source/allocation/correction consumption, ledger conservation, own-file, review contract, earnings and adjustment/reversal tests. Trusted controls must cover three booking event handlers with redelivery, reimbursement creation, invoice mark/release, invoice cuts/reversals/close/reopen and batch grouping. Use existing suites where they meaningfully assert those contracts; do not claim authenticated coverage from application fixtures alone.

## File ownership, mocks and closeout

| Owner | Exclusive write scope |
| --- | --- |
| Native Sol implementer | Claim application helper/call sites, private stored-result authority service/HTTP seam; `internal/platform/idempotency/idempotency.go` optional metadata plumbing; `cmd/api/main.go`, clinical receipt integration and new claim gate; native implementation tests under agreed unique filenames; minimal controlled fixture provenance updates. |
| Mock Sol implementer | `web/packages/api-client/src/mocks/claim-handlers.ts`, `claim-source-handlers.ts`, dedicated authority tests; existing `m5-claim.test.ts`, `m7-claim.test.ts`, `claim-source-inpatient.test.ts` only where needed. |
| Independent Sol reviewer | Read all runtime changes; independent authenticated tests in new agreed `cmd/api/claim_authority_review_test.go` or unique split files; review notes. Send runtime fixes to the native owner, avoiding concurrent shared-file writes. |
| Root | Integration, service/database lifecycle, final frozen verification, report/HANDOVER/roadmap updates. |
| Astra | This plan only. |

Mocks must use operation-specific visibility/provider checks and the exact selected stage. Do not globally change `organizationScope` or unrelated billing helpers. Preserve exported claim totals/invoice helpers and clinical projection. Durable idempotency lock waits, trusted receipt persistence and worker transactions are native acceptance; explicitly document mock gaps rather than claiming parity from fresh-route tests.

After source freeze run affected claim application/HTTP, platform idempotency, `cmd/api`, billing application/gateway and changed worker/seed compilation; retain earlier health/case/report/stay/clinical regressions because shared receipt plumbing changed. Run focused mocks, API-client typecheck and scoped formatting/lint; Go formatting/vet/pinned lint and API build. Broaden only for actual dependency changes or failures. Confirm no OpenAPI/migration/generated-input change before omitting generation.

Closeout evidence and remaining-work distinctions are recorded in the [claim authority report](I10-04-claim-authority-report.md). This local package does not complete WP-I10-04, certify production or authorize the next candidate automatically.
