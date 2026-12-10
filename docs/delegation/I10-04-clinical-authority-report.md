# I10-04 clinical authority report

Date: 2026-10-15. Planning owner: Astra. Integration owner: root. Status: COMPLETE for the bounded local implementation, verification and shared lifecycle closeout.

## Authenticated pre-fix finding

The independent authenticated red test for mixed provider projection reproduced a clinical disclosure before the fix. A provider-app session had base `health.case.read` grants for providers A and B and `health.clinical.read` for provider B. `GET` on provider A's case returned `200` with `CLINICAL` projection and the synthetic `notesClinical` sentinel; the expected result was financial-only with no clinical note.

## Current implementation and verification status

Clinical and sensitive permission checks now use trusted per-resource provenance for health cases, encounters, medical reports and inpatient stays, and for current and historical claim versions. Invoice allocation descriptions use the invoice provider. Allocation-person identity is unavailable to this projection, so PERSON-only clinical authority remains FINANCIAL rather than exposing mixed-person descriptions. The existing invoice contract ignores an unrelated health-purpose header. `PutLines` round-trip preserves hidden claim-line diagnosis/report links and descriptions under an unrelated clinical grant.

The mutation replay path covers 33 mutation routes and 34 response scenarios. It retains original-resource metadata and rechecks fresh command permission plus any clinical and sensitive requirements after an idempotency lock wait. Authorized replay returns the exact cached bytes without rerunning the command. Sensitive clinical replay requires a current valid purpose, which may differ from the original purpose. Legacy financial receipts remain safe under existing command authority unless the command itself has a clinical prerequisite; legacy clinical receipts without sufficient context deny. Diagnosis authoring receipts require clinical authority but do not require sensitive-read authority or an access purpose. Scoped explicit seed/fixture changes use only existing clinical permissions; no new role grant or durable seed was added.

The final authenticated clinical coverage passed 11 top-level scenarios (13 including subtests). Coverage included mixed providers and PERSON scope, current-purpose and changed-sensitivity checks, a real idempotency-lock revocation, legacy clinical and financial receipts, diagnosis authoring, and claim/invoice/correction receipts across revoke and restore. Focused real-database application tests passed for current and historical claims, mixed-person invoice projection, and `PutLines` preservation. These cases are included in the final aggregate below; earlier focused counts are superseded by that measured receipt.

The nine-package full suite completed at **2026-10-15 07:41:33Z**, passing **331 top-level tests / 444 including subtests**, with zero failures or skipped tests. Scoped vet, pinned lint (zero issues), and API build passed. All 232 captured Go source hashes stayed unchanged during the run. No SQL change or sqlc regeneration was required by this clinical slice.

| Package | Top-level / including subtests | Seconds |
| --- | --- | --- |
| health/application | 50 / 69 | 168.155 |
| health/transport/http | 32 / 35 | 112.273 |
| claim/application | 57 / 76 | 226.827 |
| claim/transport/http | 2 / 2 | 0.178 |
| billing/application | 124 / 162 | 460.424 |
| billing/transport/http | 3 / 3 | 0.191 |
| cmd/api | 31 / 47 | 112.508 |
| cmd/seed | 21 / 39 | 41.898 |
| platform/idempotency | 11 / 11 | 34.574 |

Ignored local evidence: `tmp/i10-04-clinical-authority/receipt.json`, `tests.jsonl`, `static-checks.json`, `source-hashes.json`, and `source-freeze-check.json`. The API artifact is `tmp/i10-04-clinical-authority/api.exe`.

After the accepted report-read tests, the shared final demo reload completed at 08:23:14Z and test-database cleanup at 08:24:11Z. API/Admin/Provider/Member readiness passed, native service processes were unchanged, and only owned PostgreSQL 56432 was stopped after confirming zero other clients and fixture databases. The demo runs the final clinical/report-read implementation; durable PostgreSQL 5432 remains listening. See the [shared lifecycle receipts](I10-04-report-read-authority-report.md#verification-and-lifecycle). No browser or production checks were run, and no durable seed or migration was added. Broader base-command permission scope and non-export document authority remain out of scope.

## Scope inventory

The review inventory records 33 mutation routes and 34 response scenarios: case/encounter (5), report (8), stay (5), claim (10, including case-source financial projection), and invoice (5, including correction create mode). The route inventory was checked independently; representative authenticated regressions and the full affected suites passed. This does not mean there is a separate authenticated test for every route/scenario combination.

## Related completed work

The bounded export authority slice remains complete under its separate [plan](I10-04-export-authority-plan.md) and [report](I10-04-export-authority-report.md). Settlement and reimbursement evidence remains recorded in their respective reports. This clinical follow-up does not reopen those completed slices.

