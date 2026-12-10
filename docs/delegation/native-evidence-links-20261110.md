# Five native evidence links — 2026-11-10

The five named tests from the completion plan ran with `KAPSORA_TEST_ADMIN_DATABASE_URL` loaded from the local `.env`. Each test used its native fixture and executed without a skip. The exact output is `tmp/full-acceptance-20261110/completion-native-five-links.log`.

```text
go test -count=1 -v ./internal/identity/application ./internal/benefit/eligibility ./internal/document/transport/http ./internal/document/application ./internal/claim/application -run '^Test(SessionExpiryByIdleTimeoutAndAbsoluteLimit|CheckBoundaryServiceDates|DownloadBeforeAndAfterTheScan|ProviderScopeHidesAnotherProvidersDocuments|ManualReviewPreservesSubmittedContractPrice)$'
```

| Test | Result | Assertion |
|---|---|---|
| `TestSessionExpiryByIdleTimeoutAndAbsoluteLimit` | PASS, 4.76 s | Idle and absolute expiry |
| `TestCheckBoundaryServiceDates` | PASS, 5.23 s | Enrollment/service date edges |
| `TestDownloadBeforeAndAfterTheScan` | PASS, 5.03 s | Download refused before clean scan, accepted after |
| `TestProviderScopeHidesAnotherProvidersDocuments` | PASS, 5.07 s | Another provider's document hidden; fixture reports MinIO store and fake scanner |
| `TestManualReviewPreservesSubmittedContractPrice` | PASS, 4.92 s | Medical/financial manual review preserves submitted price, including terminal rejection |

## Financial export coverage inspection

`docs/delegation/session-privacy-completion-20261110.md` and `tmp/session-privacy-export-columns.log` show native render/download tests that assert SETTLEMENTS watermark and row count, CLAIMS line description only with a matching sensitive grant, provider row isolation, and refusal when a provider tries another provider's export. API tests there also assert provider-sensitive scope matching, wrong-app/tenant refusal, and revoked-grant download replay denial. Source inspection in that packet maps the five CSV projections and records that CLAIMS contains free-text line description. The existing hosted `tmp/full-acceptance-20261110/hosted-statement-export.json` records one reconciled row, invoice total 400, open amount 0, byte count and hash.

Those earlier receipts do not independently assert an explicit allowed/prohibited column set against financial CSV bytes, or a download refusal for a distinct unrelated role against the same ready export. A focused new native test, `TestFinancialExportColumnsAndUnrelatedRoleDownloadDenial`, now does both: it reads the rendered SETTLEMENTS CSV from the object store and compares its entire header with the explicit allowed financial column list (therefore excluding extra clinical/person columns), checks every data row's width and watermark, then uses a distinct actor with `report.read` but no `report.export` to request the same ready file. The request returns `ErrExportNotFound` and leaves `download_count` at zero. It passed without skip in `tmp/full-acceptance-20261110/completion-native-financial-export-privacy.log`:

```text
go test -count=1 -v ./internal/report/application -run '^TestFinancialExportColumnsAndUnrelatedRoleDownloadDenial$'
```

This verifies the native application service and rendered bytes for SETTLEMENTS. It does not claim a hosted download response for an unrelated role or semantic filtering of free-text CLAIMS descriptions. No production code was changed for this evidence batch.
