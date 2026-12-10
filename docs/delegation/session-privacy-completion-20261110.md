# Session and privacy completion evidence — 2026-11-10

## Scope and environment

This packet supplements A01 and A17 in `full-synthetic-test-results-20261110.md`. It uses `tmp/local-lodging-acceptance/load-runtime.ps1` and the `dbtest` harness, which creates and drops a fresh PostgreSQL database per test. All accounts, memberships, sessions, grants, exports and claims in these runs are synthetic fixture records. No existing hosted or local role account was changed. The real production router, IAM repository, RLS role, report service and PostgreSQL migrations were exercised; this is local evidence, not a new hosted deployment claim.

## A01 — session and application scope

New test: `internal/app/api/session_privacy_completion_test.go`, `TestSessionPasswordAndTenantLifecycleCompletion`. It creates two independent browser sessions for one disposable actor. The public password endpoint rejects a wrong current password (401), accepts the correct change (204), keeps the caller session, revokes the second session (401), rejects a fresh login with the old password (401), and accepts the new password (200). An unjoined tenant switch is refused (403); after a separate membership and grant are created, the switch succeeds, and an old tenant header is rejected as `TENANT_MISMATCH`. Logout removes the session row and a subsequent request is unauthenticated.

The existing `TestSessionCSRFInvalidSessionsCannotReadOrCreateClaims` was rerun against fresh PostgreSQL. Its subtests cover missing/fabricated cookies, idle expiry, absolute expiry despite recent activity, logout, revoke-all, suspended actor GET/POST/switch, and denied writes with unchanged effects. The expiry tests adjust native database timestamps; they do not sleep through an overnight boundary. `TestSessionCSRFInvalidTokensCannotCreateOrReplayClaim` remains earlier repository coverage for missing, malformed, other-session and rotated CSRF tokens, but it was not rerun in this packet.

At the time of this packet's initial run, the backoffice password route contained only an explanatory message and logout button. The frontend owner subsequently implemented password forms for all three apps, and the parent reported a local browser onboarding pass. This packet's own evidence remains API/DB behavior; consult the parent integration packet for final browser details.

## A17 — export field and clinical access matrix

The five real CSV column definitions and row mappings in `internal/report/infrastructure/postgres/exportrows.go` were inspected. Every rendered row also receives a watermark. The field categories are:

| Export kind | Fields carried | Clinical or person fields in defined columns | Extra permission |
|---|---|---|---|
| SETTLEMENTS | Reference, provider, batch, currency, due date, status, amounts | None | `report.export` |
| BATCH | Reference, provider, currency, period, status, invoice count, amounts | None | `report.export` |
| PROVIDER_STATEMENT | Invoice number/date, status, currency, amount, batch decision, payment reference/amount | None | `report.export` |
| RECONCILIATION | Scope, provider, period, run, currency, status, difference count and amounts | None | `report.export` |
| CLAIMS | Claim reference, provider, status, domain, service dates, **free-text description**, service code, amounts, currency | No explicit diagnosis, person ID/name or clinical report field; description is unstructured | `report.export` plus `report.export.sensitive` in the same scope |

`CLAIMS` intentionally permits a financial claim-line description under `report.export.sensitive`: `FINANCIAL_REVIEWER` has that permission but lacks `health.clinical.read`. The SQL at `db/queries/report.sql:826` reads `claim.claim_line.description` from the current claim version and does not join health cases, diagnoses, clinical notes, or medical reports. Thus the structured clinical record fields are not in these five export projections, while the permitted line prose appears only after a scope-correct sensitive grant. Human-authored prose can still describe treatment; the test does not claim a semantic classifier that rules out every clinical phrase in that field. No automatic clinical-note-to-financial-description copy was found in this export source path.

Rerun API tests: `TestClinicalAuthorityMixedProviderProjection`, `TestClinicalAuthoritySensitiveGrantsMatchTheSameCase`, `TestReportExportAuthorityMixedGrantScopeAndSensitiveKind`, and `TestReportExportAuthorityDownloadReceiptChecksCurrentGrantAndExpiry` all passed. They cover financial versus clinical projection, same-case/same-provider sensitive grants, non-borrowing of another provider's sensitive grant, wrong app/tenant download refusal, revocation before cached receipt replay, and export TTL refusal. The report application tests `TestARenderedExportCarriesTheWatermarkOnEveryRow`, `TestClaimsExportNeedsTheSensitiveGrant`, `TestAScopedExportCarriesOnlyThatProvidersRows`, and `TestAProviderMayNotExportAnotherProvider` also passed. These are actual DB-backed export behavior tests, not just field-name checks.

## Logs and result

| Evidence | Result |
|---|---|
| `tmp/session-privacy-completion-test.log` | New A01 test PASS, 1/1, 4.80 s |
| `tmp/session-privacy-existing-coverage.log` | Five API tests PASS, including nine invalid-session subtests, 20.68 s |
| `tmp/session-privacy-export-columns.log` | Four report application tests PASS, 14.28 s |

The new test's earlier local attempts exposed fixture setup mistakes (login rate limit, role-code length, switch response shape); these were fixed in the test. No production defect was found by the final A01 API test. The existing hosted 17-role GET campaign and RC2 statement CSV evidence are not reclassified as full per-role mutation flows here.
