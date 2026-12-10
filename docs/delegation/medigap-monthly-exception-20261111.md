# MED-BATCH-002 completion evidence — 2026-11-11

The existing `monthly-invoice-count-v1` engine already supports a configured, published following-month exception, sealed source invoice witnesses and a separate maker/checker activation. This package adds a [source-linked project profile](../pilots/medigap-monthly-exception-profile.md) for the PDF p. 19 fewer-than-50 condition. The profile explicitly separates the source facts from product interpretation of the count date, status denominator, provider/payer cohort, source membership, repeated batches and minimum/maximum waiver. It is a draft for operator review, not a hardcoded bank rule or an activated operational payer.

The backoffice factual preview now shows the published definition's count date, cohort, grouping and status set beside the actual source-month population and effective bounds. It no longer implies every profile counts all provider facilities. The editor summary explains mixed-month refusal, prior-batch population counting and the command-snapshot limit; the existing activation review still freezes and displays the full published schedule before checker acknowledgement.

Changed files: `docs/pilots/medigap-monthly-exception-profile.md`, `web/apps/backoffice/src/admin/BatchEligibilitySection.tsx`, `web/apps/backoffice/src/admin/BatchMonthlyCountExceptionSection.tsx`, and `web/apps/backoffice/src/admin/BatchMonthlyCountExceptionSection.test.tsx`. No migration, runtime engine, API contract, account data or live activation was changed in P5.

## Verification

- Native PostgreSQL 18: `go test -count=1 -run 'TestMonthlyCountReviewActualSourceRowsAt49And50|TestMonthlyCountReviewInactiveLegacyIgnoresInvalidZone' ./internal/billing/application` — passed (8.258 s). This uses actual source rows and preserves inactive behavior.
- `go test -count=1 -run 'TestMonthlyCountExclusiveThresholdAndWaivers|TestMonthlyCountCalendarMemberAndConfigurationBoundaries' ./internal/healthfinancepolicy/application` — passed.
- Native PostgreSQL 18: `go test -count=1 -run 'TestMonthlyExceptionSchemaTwoPublicationAndSeparateActivationBlockers|TestMonthlyCountReviewPublishedExceptionIsImmutable|TestMonthlyCountReviewDirectResolverRejectsReadCommitted' ./internal/healthfinancepolicy/infrastructure/postgres` — passed (11.917 s).
- `pnpm --filter @kapsora/backoffice typecheck` — passed. `pnpm exec vitest run web/apps/backoffice/src/admin/BatchMonthlyCountExceptionSection.test.tsx` — 3 tests passed, including the new factual-preview dimensions assertion.
- Prettier check on the three affected admin files and `git diff --check` on owned P5 files — passed.

The native tests used only the isolated local test server on port 56432. The profile's institutional interpretation remains unconfirmed by the source; no real payer was activated and no historical month-close guarantee is claimed.
