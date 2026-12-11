# I10-04 export authority report

Date: 2026-10-15. Planning owner: Astra. Integration owner: root. Status: COMPLETE for this bounded local export authority slice; broader WP-I10-04 remains ACTIVE.

## Current measured finding

The first authenticated red regression, `TestReportExportAuthorityProviderGrantCannotQueueTenantWide`, reproduced the pre-fix behavior: a session with `report.export` scoped to a real provider `ORGANIZATION` omitted the provider on `POST`; the API returned `202 QUEUED`, while the test expected `403`. The implementation addressed this tenant-wide queueing behavior for an organization-scoped grant with omitted provider.

The report fixture now grants `report.read`, `report.export`, and `report.export.sensitive` explicitly.

## Implementation and verification status

The implementation and six independent authenticated review tests are green. The implementation applies permission-specific scope across all five export kinds and the four export operations, gates both stored receipts, and checks the actual export-document relationship, including legacy rows, wrong links, and expiry. Optional no-key behavior remains supported, and newly issued URL TTL is capped by the remaining export lifetime.

The independent reviewer verified a real idempotency-lock wait and an export-row wait followed by revocation. Before the fix, the export-row race returned a URL with status 200 and download count 1 after revocation because there was no post-lock refresh. The implementation added `LockExport` and a current-session refresh. The first rerun fixture lacked the required callback; after production-equivalent callback wiring, all six tests passed. The denied replay produced no side effects.

The final affected-package receipt records 13 packages: eight with tests and five compiled packages with no tests. It reports 91 top-level tests and 105 including subtests, with zero failures and zero skipped tests. Receipt: `tmp/i10-04-export-authority/receipt.json`.

Root's scoped vet and pinned lint passed with zero issues, the API build passed, sqlc generation verified 62 files with no drift (`tmp/i10-04-export-authority/generation-final.json`), and the 58-file source snapshot is recorded in `tmp/i10-04-export-authority/source-hashes.json`.

The demo reload receipt at `tmp/i10-04-export-authority/reload.json` records API, Admin, Provider, and Member checks passing; owned job listeners verified; native listener processes unchanged; and no seed or migration run. The API entry is `http://127.0.0.1:5181/`.

For the initial red run, the private PostgreSQL instance on loopback port 56432 was running, with zero test databases initially. It remains intentionally owned for reuse by the clinical authority follow-up; it was not stopped as part of this closeout. Temporary logs are under `tmp/i10-04-export-authority`. An initial startup attempt under the clinical work directory was stopped and restarted; no health changes were observed.

## Contract boundaries

See the [export authority plan](I10-04-export-authority-plan.md) for the full contract. URL behavior includes exact replay preservation for still-valid exports, expiry checks on the export resource, bounded TTL for newly issued URLs, and current authorization checks on each new API request. An already-issued presigned URL may remain usable until its TTL expires after grant revocation; retroactive URL revocation is not claimed.
