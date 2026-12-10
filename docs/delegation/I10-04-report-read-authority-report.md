# I10-04 reporting-read authority report

Date: 2026-10-15. Planning owner: Astra. Implementation/review: separate Sol agents. Integration owner: root.
Status: COMPLETE for the bounded local implementation, verification and shared lifecycle closeout. Broader WP-I10-04 remains ACTIVE.

## Reproduced finding

Before the correction, an authenticated provider-app session with `report.read` for provider A
and unrelated `report.export` for provider B could read B's provider statement. The test
`TestReportReadAuthorityNamedStatementUsesReadGrant` expected `403 REPORT_PROVIDER_SCOPE`
and received `200` with `providerOrganizationId=B`. A's authorized statement also succeeded.
The pre-fix focused test failed in 4.2 seconds against the owned disposable PostgreSQL instance.

## Bounded implementation

The [accepted plan](I10-04-report-read-authority-plan.md) covers exactly four GET operations:
provider statement, reconciliation list/detail, and operations dashboard. The implementation
uses only valid permission-specific `report.read` provenance. Reconciliation resource scope
is applied before pagination, and filters can only narrow it. Provider dashboards retain
their authorized claim, batch and settlement figures.

Provider batch SLA timestamps are restricted through actual review-queue BATCH work items
linked to authorized submitted/under-review batches. Provider reimbursement figures are zero
as already documented. The adopted overall-work-SLA visibility clarification also returns
zero/no timestamp for organization-only report readers; no provider ownership contract for
that global metric is invented. Tenant readers retain the existing tenant-wide figures.
The latter is a bounded implementation clarification, not a user-confirmed business rule.

The mock is aligned with these four native reads, without changing the shared grant
helper or excluded export behavior. Trusted seed callers now attach report-read provenance
only when the permission was explicitly requested; the focused pure seed boundary test passed.

## Verification and lifecycle

The independent authenticated suite passed all six `TestReportReadAuthority*` tests in
23.425 seconds without failures/skips. It covers exact statement amounts and read audit,
PERSON/PROGRAM and app selection, A/B/TENANT/other-tenant reconciliation detail/filter/cursor
boundaries, genuine versus unrelated tenant grants, dashboard amounts and aging, linked and
orphan batch SLA dates, provider zero figures and unchanged tenant figures. Two intermediate
assertions compared UTC text with an equivalent tenant-timezone timestamp; comparing parsed
instants resolved those test-format failures, with no runtime timestamp defect found.

Final affected verification:

| Check | Measured result |
| --- | --- |
| `go test ./internal/report/... -count=1 -p=1 -parallel=1` | All seven packages passed/compiled: application 83.123s, authority 0.162s, domain 0.158s; gateway, postgres, settings and HTTP had no test files. Plain output did not separately measure case/skip counts. |
| Full `cmd/api` | 37 top-level / 53 including subtests, 148.364s, zero failures/skips. |
| Full `cmd/seed` | 22 top-level / 40 including subtests, 42.756s, zero failures/skips. |
| Report mocks | 20/20 passed; API-client typecheck and scoped ESLint passed. |
| Scoped Go checks | Vet passed; pinned lint zero issues; API build passed. |
| Contract lint | Exit 0, zero errors, 11 description warnings outside this slice. |
| Regeneration | sqlc v1.31.1, oapi-codegen v2.8.0, openapi-typescript 7.13.0; final 64-file comparison had zero drift. |
| Source freeze | All 2,059 maintained-source snapshot hashes matched through final verification; subsequent closeout edits were documentation only. |

The final API/seed receipt completed at **2026-10-15 08:20:08Z**. Local ignored evidence is
under `tmp/i10-04-report-read-authority/`: `report-suite-result.txt`, `receipt.json`,
`tests.jsonl`, `static-checks.json`, `generation-final.json`, and `source-freeze-check.json`.
The independent and full-suite results overlap; they must not be added as unique test counts.

Existing dependency/secret tooling was run on the maintained-source snapshot. The
[work-package record](WP-I10-04-security.md#existing-security-tooling-and-scope-accounting)
records exact outcomes and false-positive dispositions; this is not a claim that every raw
scanner returned zero findings or that CI/external penetration testing completed.

Shared reload completed at **08:23:14Z / 11:23:14 Istanbul**: API/Admin/Provider/Member
readiness and owned listener checks passed; native PostgreSQL 5432, MinIO, ClamAV and Mailpit
processes were unchanged. No seed or migration ran. The entry is `http://127.0.0.1:5181/`.
Cleanup completed at **08:24:11Z**: zero other clients and zero fixture databases remained;
only the owned test PostgreSQL 56432 was stopped. API/UI returned 200 and durable PostgreSQL
5432 remained listening. Receipts: `reload.json` and `cleanup.json` in the same evidence directory.

No financial command, scheduler execution, durable seed, production activation or browser
walkthrough is included. Clinical, export, settlement and reimbursement slices retain their
separate completed evidence. Broader WP-I10-04 review and institutional acceptance remain open.
