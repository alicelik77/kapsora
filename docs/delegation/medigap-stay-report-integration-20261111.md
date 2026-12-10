# Stay billing and required report integration receipt — 2026-11-11

Scope: accepted MEDIGAP revision 1.9 as a workflow baseline. This receipt records Kapsora's generic, configured consumers. No bank tariff, HUV formula, live connector, accounting, backup, or deployment is claimed.

## Implemented transaction contract

- Migration 085 stores immutable tenant/program/service quantity profile versions, append-only supersession cutoff events, one billable row per stay/service and frozen billing evidence. Published profile selection is effective dated and serialized with row acceptance. A later publication does not rewrite accepted rows. The profile editor and scoped provider choices are separate from clinical occupancy segments.
- Inclusive quantity counts named civil dates in the configured tenant zone; explicit quantity uses bounded exact decimals. The admission's existing `ActualDays` and NIGHT hold reconciliation remain untouched. At discharge, a configured primary row freezes its priced billing quantity and the separate `ActualDays` entitlement debit. Ancillary rows require their own approved, matching authorization and debit their billing quantity. A nonempty row set must include the primary service.
- Configured claim source exposes only service, dates, quantities, profile and allocation provenance. It requires the exact frozen service set and quantities; a claim cannot add, omit or alter a configured row. Claim submit prices and evaluates each configured line at its frozen service start date, consumes primary original/extension holds by debit quantity and ancillary own holds, and freezes per-line quantity and allocation evidence. Positive decision and invoice readiness verify full applied receipts. Return reverses recorded draws, then correction uses fresh keys.
- Migration 086's required report resolver runs for every claim line before any hold draw. Missing, invalid or ambiguous required coverage blocks submit with role-safe `REQUIRED_TREATMENT_REPORT`. One valid candidate may be bound to the draft in the same transaction. The claim snapshot freezes requirement version/source and approved report version/clean document object IDs. Manual positive and invoice readiness require the submitted version's per-line report proof. Historical versions use the requirement publication state as of their submit time, including later superseded configurations. Financial responses do not disclose report IDs or clinical text.

## Executed checks

Isolated PostgreSQL 18 at `127.0.0.1:56432` with disposable test databases:

- `TestConfiguredOvernightStayBillsTwoCivilDaysButDebitsOneNightAndOwnAncillary` passed: 23:00→01:00 stay, two priced rows, primary billing 2/debit 1, ancillary billing/debit 2 on its own authorization, frozen snapshot, approved total 1300, real invoice create/allocation/submit.
- `TestConfiguredStayReturnReappliesFrozenDebitNotBillingQuantity` passed: return restores exactly one NIGHT, original receipt persists, corrected version consumes exactly one NIGHT under a new key.
- `TestConfiguredRequiredReportBlocksClaimBeforeAnyDebit` passed: required report absent, no hold consumption and no allocation rows.
- `TestConfiguredAncillarySourceUsesFrozenStartDateForReportChoice` passed: ancillary report valid only on its later start date is selectable through the source handoff by a clinical user; configured required-report submit succeeds, freezes requirement/version/source and exact clean document object ID, then creates, allocates and submits a real invoice for 1050.
- `TestStayQuantityProfileSupersessionKeepsPublishedContentAndCutsSelection` passed: before/at cutoff, no fallback after successor end, immutable old content, overlapping unrelated publish refused.
- `TestStayBillingHashUsesCanonicalEvidenceValues`, `TestInclusiveCivilDaysAcrossBoundaries`, `TestStayCivilDaysDoNotUseElapsedHours`, and `TestFrozenRequiredReportProofBlocksManualPositiveWithoutExactEvidence` passed.
- Root's authenticated Q configuration/replay and billable-service authority tests passed; claim/health application and transport packages compile. Full repository integration and UI suite remain the root's final gate.
- The final isolated PG18 run of `go test ./internal/claim/... -count=1 -timeout 30m` passed (application 480.470s, HTTP 0.232s); log: `tmp/full-acceptance-20261110/medigap-q-r-claim-full-final.log`.
- `TestReportStayAuthorityStayReceiptsRecheckOriginalScope` passed after preserving unconfigured discharge with a legacy authorization lacking items. The authenticated `TestStayBillingHTTPReceiptRetainsExactManageScope` passed with a configured missing-row discharge returning `422 STAY_BILLING_INVALID` and leaving the stay authorized.

## Source boundary and remaining verification

The accepted PDF supplies workflow and inclusive dated-row behavior. Profile source references, service definitions, authorizations, price items, rules and report requirements are tenant-supplied configuration; these tests do not assert MEDIGAP's unpublished tariffs or eligibility code lists. The root owns the generated-contract check, frontend build/tests, and combined authenticated journey. The profile lookup is based on the service start date; an unconfigured historical stay remains on the original one-line NIGHT path.
