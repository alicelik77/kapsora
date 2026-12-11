# I10-04 medical-report type-filter authority plan

Date: 2026-10-16. Planning owner: Astra (`gpt-6-astra`). Integration owner: root.
Status: **COMPLETE LOCALLY (2026-10-16)**. Native implementation, authenticated RED/GREEN, maintained mock, contract generation, final-source/static acceptance and shared service lifecycle closeout are recorded in the [accepted report](I10-04-report-type-filter-authority-report.md). The next candidate is the [health access-log authority plan](I10-04-health-access-log-authority-plan.md), PLANNED ONLY; no implementation has started.

## Finite boundary and reason to choose it

One read route: **GET `/api/v1/medical-reports`**, operation `listMedicalReports`, specifically the optional `reportType` filter. There are no command receipts in this package. Preserve the existing `health.case.read` resource boundary and per-row clinical decision; make the filter obey those decisions before it affects membership or pagination.

Source inspection identifies a concrete inference path: `ListMedicalReports` in `db/queries/medical_report.sql` compares the stored clinical `report_type` before LIMIT, while `application.ListReports` applies `viewReport` only after selection. A caller who receives financially projected rows can submit candidate types and learn the type from which report IDs remain, even though serialization removes the field. Sensitive rows downgraded to FINANCIAL and mixed provider/clinical grant scopes have the same structural risk. The maintained mock repeats the ordering. This is a source-based finding candidate; reproduce with a real authenticated session before describing it as verified RED evidence.

This slice has an established clinical classification and exact row projection function. It is therefore more actionable than inventing ownership for heterogeneous historical access-log events, generic document targets or person retention. Broader WP-I10-04 stays ACTIVE.

## Established contracts and callers

| Source | Established behavior and implication |
| --- | --- |
| `docs/delegation/WP-I5-02-medical-report.md`, section 2.5 | Report type/subtype are clinical; financial projection must disclose nothing saying what was wrong with the person. Filter membership must respect that classification too. |
| `api/openapi/kapsora-v1.yaml`, `listMedicalReports` | The list has keyset paging, financial and clinical projections, and never returns 428 for a sensitive row. Its `reportType` description incorrectly argues that financial projection prevents disclosure after filtering. Correct this contract description as part of the package before runtime changes. |
| `internal/health/transport/http/report.go` | Handler requires `health.case.read`, parses access headers and trims reportType. Other filters include person, case, root, provider, status and validOn. No new endpoint or grant is needed. |
| `internal/health/application/report.go`, `projection.go` | `viewReport` calls `decide` using the report's PersonID and IssuingProviderOrganizationID. FINANCIAL is forced by FinancialOnly, absent/mismatched clinical grant, or a sensitive case without the matching sensitive grant or valid purpose. List mode suppresses the single-read 428 and records SEARCH only for returned clinical rows. |
| `internal/health/application/ports.go` | Base report access uses only `health.case.read` scopes. A valid tenant grant or matching organization grants give resource access; missing/unsupported provenance yields an empty scope. Preserve this boundary, including its existing PERSON limitation; filtering must not invent new resource access. |
| `projection.go`, `ClinicalGrantFor` | Clinical and sensitive authority use their own app-filtered permission scopes and report identity. TENANT requires a well-formed nil ID; ORGANIZATION requires a matching provider; PERSON requires exact person plus the resolver's unambiguous PersonScope. Do not substitute the broader base read scope or borrow unrelated grants. |
| `db/queries/medical_report.sql` | The list joins the report's case and treats an unattached report as STANDARD. It orders by `(created_at DESC, id DESC)`. Eligibility must be resolved before the limit+1 probe and cursor generation. Preserve the same sensitivity/provider facts as `viewReport`. |
| `internal/identity/application/roles.go` | SPONSOR_HR has tenant case-read but no clinical grant. PROVIDER_STAFF has organization case/clinical grants and no sensitive grant. MEDICAL_REVIEWER has tenant case/clinical/sensitive grants. Standard MEMBER has no health.case.read and must not gain this route. TENANT_ADMIN/AUDITOR are not substitute clinical readers merely because they administer/audit. |
| `web/packages/api-client/src/medicalreport.ts` | The SDK exposes reportType and optional access context. Keep the parameter and response types; document its clinical eligibility. |
| Maintained web callers | Provider case and version lists use caseId/rootReportId; backoffice review list uses status. A search of `web/apps` found reportType in editing/rendering/tests, not a list caller relying on financial type filtering. Recheck at package start. |
| Direct application callers | `cmd/seed/staffmember.go` lists by person with FinancialOnly to avoid adding clinical reads; `cmd/seed/healthscope.go` lists by person. Neither supplies reportType. Preserve both source contracts without running seed. Other public ListReports calls found were the HTTP handler. |

The existing reporting-read authority report concerns the separate reporting module's statements/dashboard, not this medical-report filter. The report/stay and clinical reports explicitly leave report-type inference open; do not count their acceptance as this package's evidence.

## Proposed bounded contract correction

Adopt the following behavior in the API description, SDK comment, native implementation and mock. This is a proposed implementation clarification derived from existing clinical classification, not a claim of user-confirmed business policy.

- With reportType omitted or normalized to empty, preserve the current list exactly: all base-authorized matching reports, each in its earned projection, with current paging, purpose validation and audit behavior.
- With a nonempty reportType, return only reports that both match that code and would receive **CLINICAL on this request**. A FINANCIAL row must not contribute an item, count, page boundary, nextCursor or type-dependent error.
- A caller with case-read but no eligible clinical rows receives `200` with empty items and no nextCursor for every candidate code. The same applies to FinancialOnly, even when the caller otherwise holds all grants. Do not silently ignore the type filter and return unrelated financial rows.
- STANDARD reports need their own matching clinical grant. SENSITIVE reports additionally need their own matching sensitive grant and a validated nonempty purpose. A purpose string alone grants nothing. Missing purpose on this list narrows the eligible set; it does not introduce 428 or a per-row refusal.
- Keep the existing validation of access headers and reference purpose codes before the database result is used. Invalid headers/purpose keep their existing response independently of whether a candidate type happens to exist. Do not introduce a catalogue-existence oracle for reportType.
- Root/case/person/provider/status/date filters can only narrow the already eligible set. They cannot confer clinical authority. Unknown and hidden matching types are indistinguishable to callers without the corresponding clinical visibility.

Filtering necessarily reveals the type of returned clinical rows; that is permitted by their existing projection. This package closes type-dependent membership/cursor disclosure from financially projected rows. It does not claim that all financial metadata is inference-free or that response timing is indistinguishable.

## Implementation boundary

Prefer adding explicit clinical filter eligibility to `ReportQuery` and `ListMedicalReports`, derived from validated request context and access request. Apply it in SQL before ordering/limit whenever reportType is nonempty. Use distinct clinical and sensitive provenance; model denial explicitly. Do not treat nil/empty scope ambiguity as unrestricted access. If PERSON eligibility is represented, bind it exactly as `ClinicalGrantFor` does and intersect it with the unchanged base case-read boundary. No new member access is authorized.

Keep `decide`/`viewReport` as the projection authority. A focused equivalence matrix must prove any SQL eligibility predicate agrees with `decide` over stored report identities, STANDARD/SENSITIVE and access requests. A simple `rc.Has(health.clinical.read)` guard is insufficient for mixed grants, sensitive narrowing and FinancialOnly. An organization-only helper that discards tenant/person semantics is also insufficient. Guard malformed alternatives individually so one malformed grant does not veto another valid grant.

Do not fetch one unfiltered page and drop hidden rows afterward: page length, nextCursor and skipped authorized rows would remain wrong. Do not scan unbounded tenant history in application code. The preferred change is bounded SQL filtering plus generated query mapping; no schema migration or durable data change is needed. If an alternative is justified, it must satisfy the same pre-pagination eligibility and bounded-query contract and be reviewed before adoption.

Only returned clinical rows receive one SEARCH success access event each. Limit+1 probes and excluded rows receive none; the list creates no DENIED event for sensitive narrowing. Preserve atomicity of the read's access events. No business audit, report/version/state mutation, document/storage call, receipt metadata or lifecycle change belongs here. Free-text clinical content, type codes used as clinical facts and access reasons must not be copied into new evidence logs or generic audit detail.

Expected native files are the report application/query port, PostgreSQL mapping, `db/queries/medical_report.sql` and generated query output, plus focused tests. Shared projection/helper edits require coordination and evidence that single reads/commands/receipts retain their accepted semantics. Expected web changes are the medical-report list mock, dedicated parity tests and SDK comments. Contract changes should be descriptive only unless a demonstrated necessity is separately recorded.

## Acceptance matrix

| Area | Required evidence |
| --- | --- |
| Authenticated RED | Real SPONSOR_HR session queries a known report by person/root plus a matching and a different type. Before the correction, demonstrate type-dependent report membership without the type field. Also reproduce a sensitive-row or mixed-scope example. Store redacted identities and results, not clinical narrative or credentials. |
| Established standard roles | SPONSOR_HR retains ordinary financial lists but all type-filtered lists are empty. PROVIDER_STAFF filters own STANDARD rows and cannot select own sensitive rows without sensitive authority. MEDICAL_REVIEWER with valid purpose filters eligible sensitive rows. Standard MEMBER remains refused. No role grants change. |
| Exact provenance | Base case-read(A/B or TENANT), clinical(A), sensitive(B) must not combine into sensitive clinical visibility in either provider. Test valid TENANT alternatives, unrelated grants, other-app grants, missing/empty/zero/malformed/unsupported provenance and valid-plus-malformed alternatives. Test accepted PERSON semantics only without extending base read access. |
| Request decision | FinancialOnly returns empty filtered results even for full clinical/sensitive authority. Missing purpose excludes sensitive matches without 428; valid purpose includes only earned matches; invalid purpose/header preserves existing validation response. Include reports without case/provider and wrong-tenant/unknown filters. |
| No hidden-type influence | Change only the stored type of an otherwise hidden financial/sensitive/foreign-provider row and prove the authorized result IDs, order, nextCursor and status remain identical. Test known, different and unknown candidate codes. Include rootReportId/personId probes and financial-only requests. |
| Pagination | Interleave more than one page of eligible and hidden rows with tied timestamps. Verify complete keyset traversal with no duplicate/missing authorized rows; limit=1, hidden matches at the boundary, no eligible matches and limit+1 probe. Adding/removing/changing hidden matches must not change visible page boundaries/cursors. |
| Audit/effects | Exactly one SEARCH event per returned clinical report; none for excluded rows, financial results, lookahead or sensitive narrowing. Assert report/version/usage/document/receipt and business-audit state unchanged. No free-text evidence leakage. |
| Preservation | Unfiltered clinical/financial list, single-read 428/refusal, report/stay authority and affected clinical receipt tests retain behavior. Existing seed helpers compile without execution. No broader seed/service lifecycle is delegated. |
| Maintained mock | Same filter normalization, projection eligibility, empty-page behavior and pre-pagination filtering. Dedicated tests for sponsor, provider, mixed grants, sensitive purpose, FinancialOnly and hidden-row pagination. State its in-memory cursor/audit limitations; it cannot prove PostgreSQL behavior. |
| Contract/static | Correct the misleading reportType description and SDK comment before runtime acceptance; lint contract, regenerate using pinned repo tools, record planned output delta and repeat-generation stability. Run relevant Go format/build/vet/pinned lint and web typecheck/ESLint/Prettier, plus diff checks. |

Audit expectations are part of acceptance because this remains a clinical read, even when membership is determined using a clinical filter. No synthetic business mutation is needed beyond disposable fixtures owned by root.

## Useful ownership and gates

1. **Root** accepts legal-hold work, releases its freeze, captures the new maintained-source/contract baseline and owns all disposable-DB/service lifecycle. Root integrates the descriptive contract change before dependent code.
2. **Sol native owner (`gpt-6-sol`)** implements the one-route eligibility/query change and focused predicate/paging tests. Own report application/port/mapping/query/generated files explicitly; avoid editing shared projection files unless necessary.
3. **Independent Sol reviewer (`gpt-6-sol`)** owns separate authenticated RED/GREEN tests and reviews clinical equivalence, hidden-row metamorphic tests, cursor and audit effects. It does not edit native owner's files or run shared database lifecycles independently.
4. **Sol web owner (`gpt-6-sol`)**, after native semantics settle and a slot is useful, aligns the medical-report mock and substantive parity tests in disjoint files. **Luna (`gpt-6-luna`)** can handle bounded SDK/contract comment reconciliation, static inventory and final evidence documentation supplied by root; do not assign the security predicate implementation as routine work.
5. **Root** serializes actual DB runs, freezes final source, runs affected suites/static checks, reconciles exact top-level/subtest counts and failures/skips, then records a finite report and local lifecycle receipts. Use `tmp/i10-04-report-type-filter-authority/` for ignored evidence. No package completion advances from this plan alone.

## Explicit follow-on boundaries

Health access-log authority is still open. `ListAccessLog` currently has a handler-level `audit.read` check, while its application/repository query uses tenant, HEALTH classification and optional person only. Standard TENANT_ADMIN/AUDITOR hold tenant audit grants; the backoffice security list and person tab are actual callers. The API's member-right wording does not establish a MEMBER permission path, and historical access events expose actor/resource/person/purpose/reason across multiple resource types without a stored provider owner. A later access-log package should first settle valid audit scope behavior and historical event ownership; do not infer ownership from the reader actor, current person associations or whichever health record survives. This report-type package neither fixes nor certifies it.

Other nonclaims: legal-hold person/aggregate authority and retention, ordinary member document ownership, generic document target policy, other clinical/financial inference channels, changes to claim/report coverage or command receipts, whole authentication/session review, dependency rescanning, manual screens, browser acceptance, external integrations/penetration testing, deployment or institutional approval. Preparation of this plan performed source reads and this new document write only: no DB/service access, tests, seed, migration, browser, commit or external browsing.
