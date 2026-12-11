# I10-04 health case resource authority plan

Date: 2026-10-15. Planning owner: Astra. Integration owner: root.
Status: COMPLETE locally. Authenticated RED, implementation, independent review, integrated verification, app reload/recovery and disposable-service cleanup are recorded in [the closeout report](I10-04-health-case-authority-report.md). WP-I10-04 remains active for its separate wider scope.

## Selected finite package

The user authorized continued local work after the previous authority/scanner/lifecycle cycle. Select the base resource authority of the case, encounter and diagnosis family: four reads, five commands and the five corresponding stored command receipts. This is a bounded follow-up under WP-I10-04, not a declaration that its wider security review is complete.

Non-export document/link authority remains a separate candidate. Its established contract intentionally shares tenant-owned documents with organization callers, combines all linked permissions, and supports digest deduplication and polymorphic links. Do not resolve those ownership questions by silently making tenant-owned documents tenant-only. This package changes no document/export behavior.

## Source evidence and existing semantics

- `internal/health/application/ports.go` defines `Scope` as a provider boundary and builds it from flattened `rc.Scopes`. No organization entry becomes unrestricted; unrelated organization grants are combined.
- `case.go`, `encounter.go` and `diagnosis.go` pass this flattened scope into case/encounter reads and command locks. `CreateCase` uses shared `checkProvider`, which also reads the flattened scope. These are source findings requiring red reproduction, not already measured failures.
- `db/queries/health.sql` explicitly defines tenant-wide versus provider-owned cases, applies the boundary before keyset paging and child traversal, and hides foreign cases as not found. It explicitly excludes nil-provider back-office cases from organization readers, unlike documents.
- `docs/delegation/WP-I5-01-health-case-encounter-visibility.md` sections 2.2, 2.5 and 2.6 separate base case access from clinical projection and preserve the existing lifecycle checks. `internal/identity/application/roles.go` grants base health authority to tenant/provider roles; MEMBER has no health case permission. This plan adds no member base entitlement.
- `internal/identity/application/lens_test.go` establishes app-eligible permission provenance and an AppAny union without borrowing an unrelated permission's organization scope.
- Completed clinical protection in `projection.go` already evaluates clinical/sensitive grants against the actual person/provider. Keep it independent of the base permission below.
- `cmd/api/main.go` wires the five selected commands through `idempotentClinical`. `cmd/api/clinical_stored_result_authority.go` refreshes command permission presence and checks original clinical metadata, but does not enforce the base manage permission's provider scope. Consequently both financial and clinical successful receipts need this additional boundary.
- `web/packages/api-client/src/mocks/health-handlers.ts` uses flattened `organizationScope` in its private `visible`, `findCase` and create path. Keep the affected mock operations aligned with the native service; do not change the global helper for unrelated modules.

## Exact route and permission inventory

All routes are under `/api/v1`.

| Method and route | Base permission | Resource | Existing additional requirement |
| --- | --- | --- | --- |
| GET `/health-cases` | `health.case.read` | Each case's provider; authority before paging | Existing per-row clinical projection |
| GET `/health-cases/{caseId}` | `health.case.read` | Stored case provider | Existing clinical/sensitive/purpose projection |
| GET `/encounters/{encounterId}` | `health.case.read` | Parent case provider | Existing clinical/sensitive/purpose projection |
| GET `/encounters/{encounterId}/diagnoses` | `health.case.read` | Parent case provider | Existing scoped clinical/sensitive/purpose read requirements |
| POST `/health-cases` | `health.case.manage` | Validated input provider, then stored case | Existing enrollment/request/provider validity and response projection |
| POST `/health-cases/{caseId}/close` | `health.case.manage` | Locked case provider | Existing lifecycle/version checks and response projection |
| POST `/health-cases/{caseId}/encounters` | `health.case.manage` | Locked parent case provider | Existing scoped `health.clinical.read` prerequisite |
| POST `/encounters/{encounterId}/end` | `health.case.manage` | Locked parent case provider | Existing scoped `health.clinical.read` prerequisite |
| PUT `/encounters/{encounterId}/diagnoses` | `health.case.manage` | Locked parent case provider | Existing scoped `health.clinical.read` authoring prerequisite |

Receipt commands: `health_case.create`, `health_case.close`, `health_encounter.create`, `health_encounter.end`, `health_diagnosis.put`. No other routes or receipt commands are silently brought into this package.

## Authority contract

1. Resolve the named operation permission from `rc.PermissionScopes[permission]`, with `rc.Has(permission)` and app eligibility already established by the identity resolver. A syntactically valid TENANT grant (no scope ID) grants tenant-wide access. Otherwise union only valid nonzero ORGANIZATION IDs for that same permission. Unrelated permissions, flattened scopes, `NonPersonPermissions`, an absent scope map and malformed scope IDs cannot create authority.
2. PERSON and other unsupported scope kinds do not authorize this provider-bound base operation. They do not veto a separate valid TENANT/ORGANIZATION grant. This preserves the existing provider/tenant base model; exact PERSON clinical grants remain independently supported and this package does not add role permissions.
3. For detail/child reads and existing-resource commands, pass the operation-specific scope to the repository lookup/lock. A foreign or nil-provider row outside an organization grant remains the existing not-found response. No successful base lookup or child disclosure is obtained by holding clinical permission elsewhere. For lists, apply scope before filtering, limit and cursor creation; a user filter can only narrow it.
4. Create requires manage authority for its requested provider, or valid tenant manage authority if provider is absent. Preserve existing provider existence and enrollment/request validation; do not treat this as new authority over every referenced enrollment/request. A non-authorized provider create uses the existing provider-scope refusal. No-authority requests must fail closed, never become unrestricted.
5. Commands require manage, not an extra case-read grant. Valid manage-only callers retain their existing financial response; create/end encounter and diagnosis authoring still require their existing independent clinical prerequisite. Base and clinical authority must both apply to the same stored parent resource. A tenant grant for the operation must not be accidentally narrowed by an unrelated organization or PERSON grant.
6. Do not globally redefine `scopeOf` or shared `checkProvider` for stays/reports. Add operation-specific helpers or parameters and route only the selected call sites through them. Audit callers before changing shared helpers. No global IAM fallback or synthetic tenant privilege is permitted to make tests pass; direct test contexts need explicit provenance.

## Stored receipt contract

Every successful stored outcome for the five commands needs current session/app/permission authority and current `health.case.manage` scope for the original case provider, regardless of FINANCIAL, CLINICAL or AUTHORING response. Retain all completed clinical/sensitive/purpose gates, including the existing independent clinical prerequisite for the three authoring commands. PutDiagnoses still does not acquire a new sensitive-read/purpose authoring requirement.

Use trusted stored clinical metadata where complete, with existing kind/ID/shape validation. For legacy successful financial receipts, a narrow trusted repository lookup of the original response/resource ID may recover the immutable parent case provider/person; never trust a caller-supplied replacement provider or a response field alone as ownership proof. Path IDs, response IDs and metadata must agree where applicable. If original resource authority cannot be established, fail closed. Do not remove the clinical gate's deliberate rejection of legacy clinical receipts lacking original sensitivity provenance. The compatibility strategy must be explicit in tests/review; no generic permission-presence fallback.

Place the selected base-resource receipt gate in the existing optional response-aware seam and refresh authority on the post-idempotency-lock path, not only before a possible lock wait. Keep original response status/body/ETag byte-exact when authorized. Replays must not rerun writes, state transitions, If-Match preconditions or clinical authorship; a case closed by the original command must still replay successfully under restored authority. Denied successful-receipt replay must expose no stored body and must not append business writes, business-audit, clinical-access or outbox effects. Existing IAM `authorization.denied` security audit records remain expected on refusal; they are distinct from replaying the original business or clinical-access event. Preserve existing handling of cached unsuccessful outcomes; this package does not redesign generic idempotency hashing or storage.

## Red-first acceptance and fixtures

Use the isolated disposable test PostgreSQL under root ownership; no durable database, demo seed, browser/manual proof or external service is needed. Root restarted the owned cluster on port 56432 for this follow-up and controls test serialization, source freeze and final cleanup.

- Build one tenant with providers A/B, cases for each and a nil-provider case, distinct persons/enrollments, encounters and standard/sensitive diagnoses; include another tenant. Use real authenticated role grants for API regressions, not only hand-built contexts.
- Establish RED: read(A) plus unrelated manage/clinical(B) must not list/read B; manage(A) plus unrelated read/clinical(B) must not create or mutate B. Conversely, read(B) must not authorize manage(B) when the manage grant is only A. Record exact status/body and relevant unchanged row versions/diagnoses before fixing.
- Cover all four reads and all five fresh commands. Foreign child IDs cannot reveal the parent, clinical fields, diagnosis presence or lifecycle state. Authorized scoped list pages/cursors contain only authorized rows, including a foreign row positioned at a page boundary. Explicit foreign provider/person filters cannot widen scope.
- Positive controls: valid tenant grant (including AppAny with unrelated org/PERSON scopes), multiple same-permission organizations, own-provider grants, tenant nil-provider case, manage-only financial response, existing clinical authoring prerequisites, sensitive read/purpose behavior and sponsor-HR redaction.
- Negative controls: no provenance, permission presence alone, invalid/zero scope IDs, malformed TENANT, unsupported/PERSON-only base scope, cross-app borrowing and cross-tenant IDs. An unrelated invalid grant must not erase a valid same-permission grant.
- Replay all five successful commands after original manage permission revocation or provider-scope reassignment while unrelated read/clinical authority remains. Deny both financial and clinical receipts with unchanged effects. Restore the exact grant and prove identical successful bytes/ETag with one original business effect. Include legacy financial provenance recovery or explicit fail-closed handling, and malformed/mismatched metadata rejection.
- Include at least one real idempotency claim-lock wait: revoke/reassign manage scope while waiting and prove no old receipt escapes after lock acquisition. Reuse existing clinical race infrastructure rather than invent a timing-only test.
- Add focused mock negatives/positives for the nine affected operations using permission-specific scope, preserving current mock idempotency behavior; native authenticated tests own durable receipt/race evidence.

## Ownership and validation order

1. Root accepts/fixes the boundary and owns service/test lifecycle. No more audit candidates start automatically.
2. Sol implementation owner: native operation scope helper, the selected application call sites, selected receipt integration, native red/green tests and small fixture corrections. Work from actual current source; preserve concurrent/dirty changes.
3. Sol independent reviewer: read the plan and source independently, own separate authenticated regression tests and review scope borrowing, omitted provider, command-only positives, all receipt modes and real lock-wait revalidation. Do not certify a whole module from one passing endpoint.
4. A separate useful implementation owner may handle `health-handlers.ts` and dedicated mock tests while native work proceeds, with file ownership agreed first. The mock is substantial authority logic, so use Sol if delegated; routine final documentation can use Luna.
5. Root integrates after source freeze. Run the affected health application/HTTP/repository and cmd/api suites plus completed clinical/identity/seed regressions where helpers or fixtures changed. Run focused mock tests, affected workspace typecheck/lint, Go formatting/vet/pinned lint and build as appropriate. No schema/API contract change is expected; verify generated drift only if generation inputs changed. Report actual commands/counts and limitations without adding overlapping tests as unique cases.
6. Only after green independent review, update a bounded report, WP-I10-04/HANDOVER/ROADMAP current snapshot and shared demo reload evidence if runtime source changed. No seed or migration. Stop owned test resources only after checking for other clients/fixtures.

## Exclusions and stopping boundary

This package does not repair medical-report/stay/claim base-command scope, request/authorization provider provenance, health access-log authority, report-type inference or non-export document/link ownership. A shared helper must not silently expand into these routes. Their existing clinical projection protection remains intact, but their general base authority is not certified by this plan.

It adds no bank policy, business metric, public schema, role grant, migration, production/durable seed, ERP/fiscal action, load/recovery run, deployment or external scan. Evening screen review and institutional/pilot acceptance remain deferred. Once the nine operations and five receipts have independent local evidence and closeout, report this finite package complete and list wider review separately; do not relabel the master plan or WP-I10-04 security complete.
