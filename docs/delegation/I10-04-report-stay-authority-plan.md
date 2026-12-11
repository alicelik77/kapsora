# I10-04 medical report and inpatient stay authority plan

Date: 2026-10-15. Planning owner: Astra. Integration owner: root.
Status: COMPLETE locally; independent authenticated acceptance and integrated closeout passed. The pre-fix report-read reproduction and current evidence are recorded in [the report](I10-04-report-stay-authority-report.md).

## Finite package

Complete medical-report and inpatient-stay base authority together: six read routes, thirteen command routes, twelve stored command codes, and the medical-report transition reached through work-item claim. This is the next substantial local package under WP-I10-04. Preserve the completed case, clinical, sensitive-purpose and receipt protections.

Claims remain a subsequent complete package, for the concrete reasons recorded below. Do not partially change their shared authorization helpers in this package. No institution policy, public API change, role grant, migration, durable seed, financial action, deployment, commit or push is authorized by this plan. No browser or manual-screen work before the evening. Root owns the disposable PostgreSQL lifecycle and test serialization; 56432 is currently stopped, and 5432/API8090/UI5181 belong to the retained demo.

## Evidence and settled ownership

- `internal/health/application/ports.go` retains flattened `scopeOf(rc)` but now has fail-closed, permission-specific `caseScopeFor`. Its valid TENANT/ORGANIZATION contract is appropriate for this package; rename/generalize locally if useful without changing case semantics.
- `db/queries/medical_report.sql` explicitly binds report access to `issuing_provider_organization_id`; absent provider is accessible only with tenant scope. `db/queries/inpatient.sql` binds stays to their own `provider_organization_id` and parent-case lookup to the case provider. These are existing ownership definitions, not inferred from report person or case provider.
- `report.go`, `reportlifecycle.go`, `inpatientstay.go` use flattened scope for list/detail/locks/reloads. Report create/patch and both stay-admission policy branches use shared `checkProvider`, also flattened. `case.go` already offers `checkProviderWithScope`.
- `reportlifecycle.go:WorkItemClaimed` reads with flattened scope before changing a report to UNDER_REVIEW. The surrounding `workflow/application/workitem.go:ClaimItem` transaction includes item claim, event and audit; a hook refusal rolls all of these back.
- `cmd/api/main.go` wires seven report receipt command codes and five stay codes. All use the clinical receipt machinery; create-stay also uses `StoredCreateStayResultGate`, which decodes the submitted provider rather than recovering the stored resource and calls flattened `checkProvider`.
- `viewReport` and `viewStay` already capture trusted clinical metadata including kind/resource/person/provider/projection/sensitivity. Keep this metadata and all its completed clinical gates.
- Report issuing provider can change on a draft. Correction creation can inherit or replace the issuing provider and copies services from the prior report. Report chains may therefore legitimately span providers; do not add a provider-equality invariant. Stay provider and parent identity have no user update route.
- `checkReportCase` verifies same person through a tenant-scoped lookup; it does not require report-management authority over the case's provider. Preserve this existing linkage rule. Similarly, do not invent equality between stay provider and case provider: the current admission path checks authority on both separately.
- `WP-I5-02-medical-report.md` and `WP-I5-03-inpatient-preauthorization.md` settle the separate report manage/review grants, stay case-manage grant, automatic report supersession and request-driven admission decisions.

## Exact operation inventory

All routes below have `/api/v1` prefix.

| Routes | Base permission and resource |
| --- | --- |
| GET `/medical-reports`; GET `/medical-reports/{reportId}`; GET `/medical-reports/{reportId}/usages` | `health.case.read`, report issuing provider; list filtering before pagination |
| POST `/medical-reports` | `health.medical_report.manage`, resolved new provider and any superseded source report |
| PATCH `/medical-reports/{reportId}` | `health.medical_report.manage`, current provider and requested replacement provider |
| PUT `/medical-reports/{reportId}/services`; POST `/medical-reports/{reportId}/submit`; POST `/medical-reports/{reportId}/cancel` | `health.medical_report.manage`, current report issuing provider |
| POST `/medical-reports/{reportId}/start-review`; POST `/medical-reports/{reportId}/approve`; POST `/medical-reports/{reportId}/reject` | `health.medical_report.review`, current report issuing provider; existing own-file rule |
| GET `/inpatient-stays`; GET `/inpatient-stays/{stayId}`; GET `/inpatient-stays/{stayId}/reconciliation` | `health.case.read`, stay provider; list filtering before pagination |
| POST `/inpatient-stays` | `health.case.manage`, requested stay provider and existing scoped parent-case/admission-payer lookup |
| POST `/inpatient-stays/{stayId}/extensions`; PUT `/inpatient-stays/{stayId}/segments`; POST `/inpatient-stays/{stayId}/discharge`; POST `/inpatient-stays/{stayId}/cancel` | `health.case.manage`, stored stay provider; extension parent-case lookup uses this same permission |
| POST `/work-items/{workItemId}/claim`, medical-report hook only | Existing worklist permission/boundary plus `health.medical_report.review` provider scope for the report transition |

Receipt codes: `medical_report.create`, `medical_report.update`, `medical_report.services.put`, `medical_report.submit`, `medical_report.start_review`, `medical_report.decide` (both approve and reject routes), `medical_report.cancel`; `inpatient_stay.create`, `inpatient_stay.extend`, `inpatient_stay.segments.put`, `inpatient_stay.discharge`, `inpatient_stay.cancel`.

## Implementation contract

1. Resolve only the operation's permission provenance with `rc.Has(permission)` and `rc.PermissionScopes[permission]`. Valid TENANT without ID means unrestricted within tenant; otherwise union valid nonzero ORGANIZATION IDs for that permission. Missing provenance, permission presence alone, malformed scopes and PERSON-only base scope grant no provider access. An unrelated or malformed grant must not veto a valid grant. Preserve app eligibility/AppAny semantics supplied by identity resolution.
2. Apply selected scope in repository reads/locks, before version/lifecycle checks and before list filtering/paging. Existing foreign-resource not-found responses remain non-disclosing. Create/replacement-provider refusals retain the existing provider-scope error. Organization-only callers cannot create/read/move to nil-provider reports.
3. Carry the command permission through response reloads. Manage-only and review-only callers must not accidentally acquire a new `health.case.read` requirement. Keep clinical/sensitive grant evaluation independently tied to actual report/stay resource. Do not add clinical authoring prerequisites that these routes do not currently require.
4. `lockForCommand` must select manage versus review explicitly; a blanket manage scope would break review-only users. Create-report correction checks the previous report with manage scope before inheriting/copying, then checks the effective new provider. Patch checks both old and new. Approval's existing atomic supersession is a consequence of approving the selected chain version; preserve that established chain lifecycle without introducing same-provider or additional old-version review grants. Add a cross-provider chain control to make this boundary explicit.
5. Use manage scope in both CreateStay paths: inactive/legacy and activated payer-context callback, including `LockAdmissionPayerContext` and `GetStayCase`. Preserve policy dates, activation acknowledgements, payer rules, reservation arithmetic and request linkage. No grant injection into request/authorization adapters. Inspect their callers and retain their established in-transaction delegation.
6. Report WorkItemClaimed keeps its existing no-op for non-report aggregates and callers without report-review permission. A caller with report-review permission scoped away from the report must not transition it; return the existing report refusal so item/event/audit roll back. Preserve own-file refusal and the no-op when the authorized report is not SUBMITTED. General workflow scope and work-item receipt authority remain outside this package: a stored work-item response does not execute this hook again.
7. Scheduler report expiry, coverage/usage consumers and trusted stay decision outbox handlers intentionally use tenant/system contracts. Audit their callers for accidental helper spillover but do not make them impersonate an interactive user or introduce synthetic tenant grants. Report type inference, access-log authority and general document/link ownership remain separate.

## Stored-result contract

Every successful receipt needs current session/app authority and the exact command permission's provider scope after the idempotency lock wait. Integrate the base check into the existing response-aware gate; preserve clinical projection/sensitivity/purpose checks and exact stored status/body/ETag. Replay must not re-run lifecycle, If-Match, admission policy, request creation, wallet hold/release, report decision or own-file business processing.

Use tenant-scoped resource lookup and trusted stored metadata to bind route ID, response ID, resource kind and immutable person identity. On create, recover the stored response ID rather than trusting the submitted provider. On report update, the provider in trusted metadata describes the original response and can legitimately differ from today's draft provider. Require current command authority for both the stored-response provider and the current resource provider; do not demand their equality. This prevents ownership transfer from becoming a receipt-disclosure path while permitting a caller authorized for both providers to replay unchanged bytes. Stay metadata provider must agree with its immutable stored provider.

Legacy strategy must be explicit: stays can recover immutable provider/person from the stored resource for financial receipts. Report receipts without trusted original provider provenance cannot safely reconstruct original ownership after a mutable-provider change; fail closed for successful legacy report receipts unless an existing immutable server provenance source demonstrably recovers that original provider. Do not infer original ownership from today's report or caller payload. Existing rejection of legacy clinical receipts lacking original sensitivity provenance stays intact.

Denied successful replay exposes no stored success body and creates no new business, clinical-access, outbox, ledger, request or workflow effects. IAM authorization-denied security audit remains permitted. Retain cached unsuccessful-outcome behavior. Test both approve and reject paths despite their shared receipt command code.

## Authenticated acceptance matrix

Root supplies one isolated native test instance; independent implementation/review tests are serialized there. Use real authenticated permissions and two providers A/B, a tenant nil-provider report, distinct people/enrollments, a second tenant, standard/sensitive cases, reports in valid lifecycle states, and stay fixtures with required request/authorization state.

- RED reproduction before fixes: read(A)+unrelated manage/review/clinical(B) must not read/list B; manage(A)+read(B) must not create/change B; report review(A)+manage/clinical(B) must not review B or transition it through work-item claim. Capture unchanged rows/versions and transactional effects.
- Exercise all six reads, thirteen command routes and the hook with permission-specific negatives. Include foreign child usages/reconciliation, keyset page-boundary contamination, explicit foreign filters, omitted report provider, report provider reassignment, correction inheritance, and each admission policy branch.
- Positive controls: own-provider, tenant/AppAny with unrelated ORGANIZATION/PERSON grants, multiple organizations for the same permission, tenant nil-provider reports, manage-only/review-only financial responses, and cross-provider correction with authority for its actual inputs. Keep clinical sensitive-purpose and sponsor-HR protection green.
- Reject missing provenance, PERSON-only, zero/invalid IDs, malformed TENANT, cross-app borrowing and cross-tenant IDs. Test unsupported scope alongside a valid grant without false refusal.
- For every receipt code and both report decision routes: revoke or reassign original operation scope while leaving unrelated permissions; deny replay without effects. Restore correct grants and require exact original bytes/status/ETag with one original effect. Cover financial and clinical receipt classes, metadata kind/ID/person/provider mismatch, and explicit legacy policy.
- Include report provider A-to-B mutation after receipt creation: A-only and B-only cannot use one side to disclose the other; A+B can replay the original receipt. Include one real idempotency lock wait with grant revocation/reassignment during the wait, based on existing clinical/case test infrastructure.
- Hook refusal must leave report status, work-item assignment/version, workflow events and business audit unchanged. Caller with no review grant retains existing no-op hook behavior; non-report item is unaffected. Native tests own this transactional evidence.

## Mocks, ownership and validation

Native implementation belongs to a Sol agent, including application helpers/call sites, receipt integration and native regressions. An independent Sol reviewer should inspect omission/transfer/scope borrowing and own separate authenticated regressions. Root owns integration, services and DB scheduling. Do not start further audit candidates automatically.

Mock scope is `web/packages/api-client/src/mocks/medical-report-handlers.ts` and `inpatient-handlers.ts`, with dedicated authority tests and existing `m5-report.test.ts`/`m5-inpatient.test.ts`. Use operation-specific visibility/find/create helpers; do not globally change `organizationScope`. The current `workflow-handlers.ts` claim mock does not emulate the report transition at all: either add narrowly faithful transactional hook behavior and tests or explicitly record this pre-existing mock gap; never claim hook parity from unrelated workflow tests. The ordinary aggregate `report-handlers.ts` is a different module and is not selected here. Root may own this bounded integration or delegate to Sol after native files are assigned.

After source freeze: run full affected health application/HTTP packages, cmd/api and changed workflow/application/gateway/policy suites; retain earlier case/clinical/report-read regressions. Run focused mock tests, API-client typecheck and scoped formatting/lint, Go formatting/vet/pinned lint and API build. Broad billing/claim packages are needed only if their code/adapters changed; otherwise record caller audit and existing regression limitations accurately. No schema/API generation is expected; compare generated inputs before deciding whether generation is necessary.

On independent green review, update a bounded report and current WP-I10-04/HANDOVER/roadmap references. Root may refresh only the owned application stack for retained demo compatibility without seed/migration, then verify API/UI health and clean private test resources after checking clients/fixtures. Evening manual screen/calendar acceptance remains separate.

## Next complete package: claims, not silently included

Source review identifies a coherent subsequent claim package, larger and semantically distinct:

- `claim/application/ports.go:scopeOf`, `service.go:checkProviderScope`, list/detail/version/adjustment/readiness, `earnings.go`, and `source.go` all retain flattened provider scopes. Source list/detail/create require `claim.create`; ordinary claim reads and earnings require their read contract. Do not borrow health-case read permission for source creation.
- `claim/transport/http/handler.go` mounts ordinary create/patch/lines/submit, stage decisions/approve/reject/return, cancel, versions/readiness/adjustments, case-source routes and provider earnings. `cmd/api/main.go` has nine clinical receipt codes plus raw `claim.adjust` idempotency.
- `review.go` determines MEDICAL versus FINANCIAL permission from the locked claim stage. Correcting scope requires stage-specific authority on the same provider, not an OR union that lets medical(A)+financial(B) review a medical-stage B claim. Stored review receipts must retain the original command stage even after the claim advances; the current clinical metadata does not encode that stage. This needs a concrete trusted provenance design before implementation, not a guess based on current status or either review grant.
- `claim.adjust` currently lacks current-authority replay integration and returns an adjustment shape rather than a clinical claim shape. Billing adjustment/system event callers must retain their explicit trusted contracts.
- Existing authorization lineage protections, manual/source-driven creation, reimbursement/lodging event creation, holds/consumption/release and invoice callbacks make a blanket shared-helper replacement unsafe. Plan this complete surface with its original-stage receipt design next.

These are source findings, not authenticated vulnerability claims. No broader health authority, general workflow security or complete WP-I10-04 certification follows from this report/stay package.

## File ownership during this package

| Owner | Files and coordination |
| --- | --- |
| Native Sol implementer | `internal/health/application/ports.go`, `case.go` helper only, `report.go`, `reportlifecycle.go`, `inpatientstay.go`, existing/new stored-result authority files; health HTTP stored-result seam; `cmd/api/main.go`, `clinical_stored_result_authority.go` and new report/stay receipt gate; implementation tests under unique filenames. Existing case receipt integration must remain intact. |
| Root/mock owner | `medical-report-handlers.ts`, `inpatient-handlers.ts`, dedicated report/stay authority mock tests; narrowly scoped `workflow-handlers.ts` changes only if adding actual report-hook parity. Root owns lifecycle scripts and final integration documentation. |
| Independent Sol reviewer | New `cmd/api/report_stay_authority_review_test.go` (or agreed unique split names) and reviewer notes. Read all implementation files; send runtime fixes to the native owner rather than editing shared source concurrently. |
| Astra | This plan only. No runtime, test database or service changes. |

If native and mock owners need a shared helper, agree ownership before editing it. The reviewer may prepare/compile independent tests while implementation proceeds, but root schedules all PostgreSQL executions. Shared `cmd/api/main.go` and clinical receipt helper files have one writer: the native implementer.
