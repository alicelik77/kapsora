# I10-04 health case authority implementation report

Date: 2026-10-15
Status: COMPLETE locally — the bounded implementation, independent review, integrated verification and service lifecycle are complete. WP-I10-04 remains active for its wider scope.

## Scope

The bounded package covers exactly four reads, five fresh writes, and the five corresponding stored command receipts. It does not certify the wider WP-I10-04 security review or change document/export behavior.

| Category | Operations |
| --- | --- |
| Reads (4) | `GET /health-cases`; `GET /health-cases/{caseId}`; `GET /encounters/{encounterId}`; `GET /encounters/{encounterId}/diagnoses` |
| Writes (5) | `POST /health-cases`; `POST /health-cases/{caseId}/close`; `POST /health-cases/{caseId}/encounters`; `POST /encounters/{encounterId}/end`; `PUT /encounters/{encounterId}/diagnoses` |
| Stored receipts (5) | `health_case.create`; `health_case.close`; `health_encounter.create`; `health_encounter.end`; `health_diagnosis.put` |

## Findings and implementation

The independent initial authenticated RED reproduced cross-provider disclosure: a caller with read authority for provider A and clinical authority for provider B received `200` and a clinical case body for B where the expected result was `404`. The captured reproduction is in `tmp/i10-04-health-case-authority/initial-red.txt`.

The implementation applies operation-specific base authority from the permission's own scope provenance. A valid `TENANT` grant is tenant-wide; otherwise valid `ORGANIZATION` IDs for that same permission form the provider scope. Unsupported `PERSON` scope does not authorize the base provider operation and cannot widen it. The helper is isolated to the selected case-family operations and leaves shared scope behavior and unrelated routes alone.

The five receipt commands now check current `health.case.manage` authority against the original stored parent after acquiring the idempotency claim. The API gate validates stored response identifiers and applicable path IDs, looks up the original case or encounter parent through the scoped service, and validates available stored clinical metadata. This covers financial, clinical, and authoring outcomes, including legacy financial receipts recovered through the trusted stored resource lookup. Existing clinical receipt validation remains independent; legacy clinical receipts without required original provenance continue to fail closed.

Existing clinical projection, sensitivity, and purpose requirements are preserved. The manage boundary supplements them and does not replace them. Existing clinical prerequisites on encounter creation/end and diagnosis authoring remain in place; diagnosis authoring does not gain a new sensitive-read or purpose requirement. Authorized replay retains the original stored response bytes and ETag and does not rerun command transitions or writes.

For denied receipt replays, `authorization.denied` security authorization records are expected. They are distinct from business audit, clinical-access, and outbox effects; a denial must not append those business effects or mutate state.

## Evidence and verification

Eight independent authenticated tests pass in the final API suite. They cover all nine fresh operations; pre-pagination and user-filter scope; valid tenant/AppAny authority alongside unrelated ORG/PERSON grants; nil-provider cases; malformed provenance; all five stored receipts after grant revocation and restoration; original bytes/ETag and unchanged business effects; stored metadata/body mismatch rejection; and a real PostgreSQL idempotency-claim lock wait with revocation while waiting. The final fixture includes a distinct person/enrollment for provider B and a fully populated second tenant with case, encounter and diagnosis records. Foreign reads and existing-resource commands are hidden, and foreign-enrollment creation is refused without effects.

The initial full run exposed two old fixture assumptions: the direct concurrent encounter-end test lacked case-manage authority, and the PERSON clinical-projection test also used PERSON as its base case authority. The first now explicitly grants case-manage only within that clinician test. The second has independent provider case-read and PERSON clinical grants under AppAny, with stricter exact FINANCIAL assertions when the person binding differs. Independent review and targeted reruns passed; runtime checks were not relaxed. The final full HTTP/API retry passed after these corrections and the added cross-tenant fixture.

The final result uses the latest complete run for each package, not a sum of overlapping runs:

| Package | Top-level passes | Including subtests |
| --- | ---: | ---: |
| `internal/health/application` | 51 | 70 |
| `internal/health/domain` | 3 | 26 |
| `internal/health/transport/http` | 32 | 35 |
| `cmd/api` | 45 | 61 |
| `cmd/seed` | 23 | 49 |
| `internal/platform/idempotency` | 11 | 11 |
| `internal/identity/application` | 38 | 53 |
| **Total** | **203** | **305** |

There are zero failing or skipped tests in these final per-package results. The health gateway and PostgreSQL adapter packages compiled but contain no tests; their Go package-level `skip` events are not skipped test cases. Final retry completed at **14:29:21Z** with 139 scoped Go source files unchanged throughout that run. Only the two rerun packages changed during the initial run. A PowerShell JSON-array enumeration error in the first hash summary was corrected against its original manifest; the raw receipt remains retained separately.

Commands used `KAPSORA_TEST_ADMIN_DATABASE_URL` pointing exclusively at owned localhost PostgreSQL 56432:

```text
go test -json -count=1 -p=1 -parallel=1 -timeout=20m ./internal/health/... ./cmd/api ./cmd/seed ./internal/platform/idempotency ./internal/identity/application
go test -json -count=1 -p=1 -parallel=1 -timeout=20m ./internal/health/transport/http ./cmd/api
```

Mock verification passed **34/34**: six new authority tests and 28 existing M5 tests (`pnpm exec vitest run --project api-client health-case-authority m5.test`). API-client typecheck, scoped ESLint/Prettier, Go formatting/vet, repository-pinned Go lint and API build passed. Sixty-six contract/generated files remained unchanged; no schema generation was needed or run. Trusted seed callers now explicitly carry only their named case permissions and corresponding scope provenance; no durable seed was executed.

Evidence is under `tmp/i10-04-health-case-authority/`: `composite-receipt.json`, `receipt.json`, `final-receipt.json`, initial/final JSON test streams and source manifests, `final-targeted-fixtures.txt`, focused RED/replay/race outputs, `mock-checks.json`, and static-check receipts. This is local scoped verification, not the entire repository CI workflow or an external penetration test.

## Running demo and cleanup

The initial reload guard found a partial owned app run: API remained listening while the UI services had stopped. App-only recovery verified all existing listeners belonged to the project's validated job, confirmed native services were healthy, and restarted only the owned app services. At **14:31:54Z / 17:31:54 Istanbul**, API/Admin/Provider/Member were all ready and all application listeners were owned. Native PostgreSQL, MinIO, ClamAV and Mailpit listener processes were unchanged. No seed or migration ran. Evidence: `reload.json`.

At **14:32:10Z**, cleanup verified zero other test clients and zero fixture databases, then stopped only owned PostgreSQL 56432. API/UI returned 200 and durable PostgreSQL 5432 remained listening (`cleanup.json`). Entry: `http://127.0.0.1:5181/`.

Evening manual screens remain deferred. Medical-report/stay/claim base authority, request/authorization provider provenance, access-log/report-type inference, non-export document/link ownership, deployment review, external penetration testing and institutional acceptance remain outside this package. The earlier dependency/secret scan evidence remains a separate historical checkpoint; it was not rerun for this source slice. The master roadmap and WP-I10-04 are not marked complete.
