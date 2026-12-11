# I10-04 medical-report type-filter authority report

Date: 2026-10-16. Planning owner: Astra. Native implementation and independent review: Sol. Mock parity: Sol. Contract reconciliation and documentation: Luna. Integration owner: root.
Status: **COMPLETE LOCALLY** for the bounded `GET /api/v1/medical-reports` `reportType` filter, including final-source verification and shared service lifecycle closeout. WP-I10-04 remains ACTIVE; broader review and the explicit limits below remain open.

## Scope delivered

This package changes the eligibility of rows when the existing `reportType` query parameter is nonempty. It leaves the route, response shape, permission catalogue, standard-role grants, schema and base `health.case.read` resource boundary unchanged. The optional filter is retained and described as returning only matching rows this request may receive in the clinical projection.

The native query applies clinical eligibility before ordering and keyset pagination. An excluded financial row cannot affect membership, page boundaries or cursor generation. Clinical and sensitive permission provenance is evaluated separately and remains bound to report identity; sensitive rows also require a valid purpose. FinancialOnly requests return no rows for a nonempty filter. Without a filter, the ordinary list remains unfiltered and each row receives its existing projection.

The implementation does not add resource access. In particular, PERSON clinical provenance follows the existing exact-person/unambiguous-person semantics and is intersected with the unchanged base read boundary. A purpose string alone does not grant access. Sensitive rows without earned access are excluded without a 428; other eligible rows may still be returned. Search audit events are emitted only for returned clinical rows.

## Authenticated evidence

The independent authenticated review reproduced both sponsor financial type-membership and sensitive type-membership leaks before the correction. Final GREEN coverage includes SPONSOR_HR, PROVIDER_STAFF, MEDICAL_REVIEWER, standard MEMBER refusal, actual app resolution and other-app/AppAny inheritance; wrong-tenant and nullable-case/provider cases; mixed and app-scoped provenance; FinancialOnly, purpose and header validation; hidden-row metamorphic checks; tied-timestamp pagination including limit 1; returned-only SEARCH auditing; and absence of report, version, usage, document, receipt and business-audit effects. The authenticated fixtures do not cover malformed or unsupported grant provenance; those cases are covered by the native eligibility matrix and maintained-mock tests below. The final GREEN review passed **3 top-level tests, with zero failures and zero skips**. This is the independent review count; it is not added to root's overlapping final campaign. Test and RED/GREEN transcripts are frozen.

The native owner's matrix compares the eligibility predicate with `decide` across 17 grant configurations, 5 resource identities, 2 sensitivity values and 3 request forms (510 comparisons). It includes malformed/unsupported provenance, empty and zero IDs, and valid-plus-malformed alternatives. These are matrix comparisons, not test counts; the independent authenticated review is separate evidence. The real SQL test executes 11 cases against disposable PostgreSQL rows. It covers tenant/provider/person provenance, mixed scopes, sensitive purpose, base case-read intersection, unattached reports and unfiltered preservation. See `tmp/i10-04-report-type-filter-authority/native-evidence.md` and the final authenticated review receipt when root records it.

## Native and maintained-mock evidence

Native source changes are confined to report listing scope derivation, its query port/mapping, the SQL query and generated query code, plus focused tests. `viewReport`/`decide`, grant roles, schema, migrations, seed, receipts and report mutations were not changed. The implementation evidence records passing application/PostgreSQL package tests, the 11-case real-SQL test and a scoped diff check. Root's final static receipt passed at `2026-10-16T06:03:46.5257023Z`: 172 Go files formatted, vet, pinned lint, build and diff check passed; the 194-file final contract hash inventory was stable. Root's final-source acceptance at `2026-10-16T06:13:09.3689361Z` records **131 unique top-level tests / 209 including subtests, zero failures and zero skips** across three serialized runs on the same final source: query 6/17, health 91/153 and API 34/39. The 266-Go-file frozen inventory had zero drift. The independent authenticated 3-test GREEN and native focused package runs overlap and are not additive to these totals. App reload and owned test-database cleanup passed with all apps healthy and durable PostgreSQL intact; see root's closeout receipts.

The maintained mock trims the filter and applies the existing per-report `decide` eligibility before sorting, slicing and cursor creation. Unfiltered behavior is preserved. Its dedicated test file adds 8 tests; the full mock suite is 35 files and 450 tests (442 earlier plus 8), all passing. API-client typecheck, scoped ESLint with zero warnings, scoped Prettier and diff checks passed. The generic mock scope helpers were unchanged. The mock uses in-memory offset cursors and event arrays, so it does not prove PostgreSQL keyset behavior, transaction atomicity or authenticated native-route behavior. Mixed scope types within one synthetic generic grant remain outside this package.

## Contract and generation evidence

The OpenAPI `reportType` description and SDK query comment now describe clinical eligibility. There is no public shape, schema, requiredness or runtime-validation change. The exact planned five contract/generated output changes were the OpenAPI description, generated Go and TypeScript contract comments, `db/queries/medical_report.sql`, and generated query Go. The 194-file contract generation inventory recorded exactly those five changed paths, zero migrations and zero public-shape changes. Root repeated sqlc across 62 outputs with no drift.

The OpenAPI lint run recorded by root used cached Spectral 6.17: 0 errors and 11 existing operation-description warnings. The earlier contract-owner report cited a historical lint receipt; this root run freshly verified the result for this package. Contract generators repeated byte-stably. See `tmp/i10-04-report-type-filter-authority/contract-description-report.md` and `generation-receipt.json`.

## Explicit limits

The package closes this one report-type membership inference path for rows that would receive only the financial projection. It does not claim response timing is indistinguishable or that all financial metadata inference channels are closed. The generic mock helper's mixed-scope behavior remains unchanged. The wider WP-I10-04 review, access-log authority, other clinical/financial inference paths, external integrations, manual screens, deployment and institutional acceptance remain open. No new permission, role grant, endpoint, response field, schema or migration is introduced.

## Verification and lifecycle

| Check | Evidence / status |
|---|---|
| Authenticated RED/GREEN | Independent final GREEN: 3 top-level tests, zero failures/skips; RED/GREEN transcripts frozen. The review covers the listed route, role, provenance, pagination, audit and effects scenarios. |
| Native eligibility | 510 comparisons against `decide`; do not count comparisons as tests. Focused application/PostgreSQL tests passed. |
| Real SQL | 11 subcases passed against disposable PostgreSQL rows. |
| Maintained mock | Focused 8 tests passed; full suite 35 files / 450 tests passed. Typecheck, ESLint and Prettier passed. |
| Contract/generation | 194 contract files inventoried; exactly five planned changed files; no public-shape or migration changes; sqlc repeat 62/62 stable; Spectral 0 errors / 11 existing warnings. |
| Root static checks | Passed at `2026-10-16T06:03:46.5257023Z`: 172 Go files formatted, vet, pinned lint, build and diff check; 194 final contract hashes stable. |
| Root final-source campaign | Passed at `2026-10-16T06:13:09.3689361Z`: 131 unique top-level / 209 including subtests, zero failures/skips across query 6/17, health 91/153 and API 34/39. The 266-Go-file frozen inventory had zero drift. |
| Service lifecycle / final source | App-only reload at `2026-10-16T06:14:19.4333941Z` found API/Admin/Provider/Member healthy, owned listeners verified and native PIDs unchanged, with no seed/migration; entry `http://127.0.0.1:5181/`. Cleanup at `2026-10-16T06:14:46.4433229Z` stopped only owned test PostgreSQL 56432 after confirming zero clients and zero leftover test databases; no 56432 listener remained, API 8090/Admin 5181 returned HTTP 200, durable PostgreSQL 5432 remained alive. Final source check at `2026-10-16T06:15:04.5345730Z` confirmed 266 Go files, 194 contracts and 3 web files unchanged from accepted hashes. See `tmp/i10-04-report-type-filter-authority/reload.json`, `cleanup.json` and `final-source-check.json`. |

The next [health access-log authority package](I10-04-health-access-log-authority-report.md) is COMPLETE LOCALLY for its bounded tenant `audit.read` authority gate; it does not infer event ownership or MEMBER rights. Its accepted report records the final tests, static evidence and lifecycle. Ordinary member document ownership is the next planned package. WP-I10-04 remains ACTIVE.
