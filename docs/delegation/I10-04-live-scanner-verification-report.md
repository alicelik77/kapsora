# I10-04: local live scanner and document-store verification

**COMPLETE LOCALLY — 2026-10-16, closed at 20:39:52Z.** The two previously skipped real-scanner checks now pass against native ClamAV and MinIO. The final acceptance combines four antivirus tests with the full document application package: **32 top-level / 51 including-subtest passes, zero failures or skips**. Existing demo business data, stored-object metadata and service PIDs were preserved. Broader WP-I10-04 remains ACTIVE.

Planning: Astra (`gpt-6-astra`), [execution plan](I10-04-next-automatic-verification-plan.md). Sol (`gpt-6-sol`) implemented the bounded test-fixture correction; Luna (`gpt-6-luna`) prepared the read-only snapshot helper and status pointers. Root reviewed, executed and reconciled the evidence. No production source, contract, migration, permission or business-rule change was made in this package.

## Correction

The old pipeline fixture queried `document.object` through an application pool without tenant context, so RLS could hide rows from cleanup. It also ignored query/removal errors. Database rows alone could miss original upload keys after deduplication. The `kapsora-test-*` prefix was used only for a connectivity probe; actual object keys use the fixture tenant.

`internal/document/application/pipeline_test.go` now records exact absent bucket/key destinations before presigned uploads, copies and writes. Pre-existing destinations cannot be claimed. Cleanup removes only the recorded destinations, verifies absence, and reports removal/stat failures as test failures. Original alias upload destinations remain tracked independently of later row changes. Two focused regressions prove unrelated-object preservation and surfaced removal errors. `KAPSORA_TEST_REQUIRE_LIVE_DOCUMENT_SERVICES=1` makes this campaign fail instead of silently falling back to memory storage or skipping its live pipeline check.

This is fixture ownership tracking for isolated tests, not a change to production storage authorization or a general concurrent-bucket garbage collector.

## Final acceptance

All commands used `-json -count=1 -p=1 -parallel=1` and local endpoints only. PostgreSQL fixtures used the owned private instance at `127.0.0.1:56432`, never the durable demo service on 5432. MinIO used `127.0.0.1:9000`; clamd used `127.0.0.1:3310`. Credentials were loaded internally without output.

| Scope | Command suffix | Top-level | Including subtests | Fail / skip |
| --- | --- | ---: | ---: | ---: |
| Antivirus client | `-timeout=5m -run . ./internal/platform/antivirus` | 4 | 4 | 0 / 0 |
| Full document application | `-timeout=10m -run . ./internal/document/application` | 28 | 47 | 0 / 0 |
| Total | Two serial test runs | 32 | 51 | 0 / 0 |

- `TestClamdFindsEicarAndClearsCleanBytes` passed at **20:35:18.603Z**, checking actual clean/infected verdicts and scanner metadata.
- `TestEicarAgainstLiveClamAV` passed on final fixture source at **20:37:59.598Z**. Its presigned upload, INFECTED result, zero secure-bucket writes, quarantine removal, download refusal, SECURITY audit and scan-history assertions executed against actual MinIO and clamd.
- Final application package completed at **20:38:54Z**. Its other deterministic scanner cases intentionally use a fake scanner for clean promotion, failure/retry, deduplication, separate logical ownership, redelivery and scanner absence. All 22 storage-backed fixture cleanup receipts say **MinIO**: one clamd and 21 fake-scanner fixtures. The two new recorder regressions intentionally use memory storage.
- Recorded daemon version at 20:37:17.846Z: **ClamAV 1.5.4 / signature 28153 / Wed Oct 14 09:24:15 2026**. This records the installed database; no signature-update or external-service claim is made.
- Static checks passed at **20:37:56.786Z**: 43 Go files formatted, scoped `go vet`, pinned lint (**0 issues**) and whitespace validation. Sol also passed compile-only verification. No API rebuild/reload was necessary for this test-only change.

The initial selected campaign passed 4 antivirus and 10 pipeline tests. Static checking then found three redundant embedded-field selectors, corrected without changing behavior; the application scope was expanded to the whole package because it shares the fixture. These initial results overlap final acceptance and are not added to the totals. The antivirus source did not change, so its original passing receipt is retained rather than rerun; aggregate receipt timestamps reflect reconciliation, while JSONL events preserve execution times.

Two local evidence-script issues were corrected: strict-mode parsing of package-level Go events without a `Test` property, and Windows PowerShell JSON-array wrapping in the closing hash comparison. Neither was an application/test failure. The latter stopped before private-database shutdown; the corrected comparison passed before cleanup. The initial three lint findings and selected-test receipts are archived.

## Preservation and cleanup

- Before/after metadata inventories contain the same **239 existing objects**, comparing bucket, key, size, ETag and last-modified values. Manifest SHA-256: `719D559C8169DFF36CF730232DD613D5AD132D1E094E2E83EF1EE5727220954A`. Existing objects were not downloaded or deleted; this is metadata comparison, not an independent full-byte content audit.
- The final application campaign recorded **42 owned destinations, all 42 absent after cleanup**, across 22 fixtures. The initial selected campaign also returned the store to its baseline. No shared-bucket sweep was used and no historical orphan cleanup is claimed.
- Read-only repeatable-read snapshots of **32 selected DEMO_A business tables** have identical row counts and SHA-256 fingerprints. Schema remains clean **73**. Sessions/audit and other tenants were outside this snapshot; tests used separate disposable databases.
- The **118-file maintained-source inventory** was stable during final verification and at closeout. Only `internal/document/application/pipeline_test.go` differs from this package's baseline. Its final SHA-256 is `6A7A734C4AC2ED6A51A169BF17533C46642532DB36FBA6C5E0B91EC0C521E73F`. Existing unrelated dirty work was retained.
- Runtime comparison at **20:39:49.583Z** found API/Admin/Provider/Member and native dependencies healthy, with the same listener PIDs on 3310, 5181–5183, 5432, 8025, 8090 and 9000. No native or application restart, seed or durable migration occurred.
- At **20:39:52.373Z**, cleanup verified zero other private-cluster clients and zero leftover `kapsora_test_*` databases, then stopped only the owned PostgreSQL instance on 56432. The test listener disappeared, API/Admin returned 200 and durable PostgreSQL 5432 remained available.

## Evidence and limits

Local receipts are under `tmp/i10-04-live-scanner-verification/`: `completion-status.json`, `test-runs.json`, `tests-antivirus.jsonl`, `tests-pipeline.jsonl`, `fixture-cleanup.json`, `scanner-version.json`, `static-receipt.json`, `lint.txt`, baseline/final source manifests, before/after object/runtime/business snapshots, and `cleanup.json`. Initial selected tests and lint findings are retained separately. These ignored local artifacts support the checked-in report; they are not published CI artifacts.

Historical live-ClamAV skips in earlier authority reports remain accurate for those campaigns. This package supplies a fresh bounded local proof; it does not retroactively change their receipts. It does not cover one combined invoice-associated upload/scan/alias/disclosure scenario, HTTP worker delivery, external integrations, a fresh dependency/secret scan, full repository CI, manual screens, penetration testing, deployment or institutional acceptance. Manual screen testing remains deferred by the user. The next separate automatic package is a fresh dependency/secret scan; existing external and institutional gates remain unchanged.
