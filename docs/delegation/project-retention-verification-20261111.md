# Document retention and live-profile verification — 2026-11-11

This report consolidates the bounded P0 retention/hold fixes and the local live-service
checks completed on 2026-11-11. It is implementation and test evidence for the listed
paths, not a deployment receipt, external penetration test, or release-wide security
certification. Both the required-live integrated native document suite and the targeted
cross-module native verification passed. Deployment migration/readback and hosted
acceptance remain pending.

## P0 implementation and review corrections

The P0 review covered organization-scoped person/aggregate hold authority, person-hold
coverage through persisted target relations, aggregate-link deletion bypasses, canonical
object/alias handling, and serialization of hold placement against purge. The existing
bounded authority packages remain scoped as cited in
[WP-I10-04](WP-I10-04-security.md); this report records the new cross-edge retention
invariants and does not replace their package receipts.

The current implementation:

- Uses the permission provenance for `document.legal_hold.manage`; restricted
  organization grants cannot infer whole-person authority. A restricted grant must
  resolve the persisted provider organization for its aggregate target. Hold placement
  and release refresh the current request context after acquiring the graph lock.
- Resolves person holds across object owners and persisted target relations, including
  service requests, medical reports, claims, bookings, health cases, and invoice/claim
  allocations. Target reassignment or relation deletion cannot silently discard a
  live hold edge.
- Guards mutable links and typed references with database triggers. Held references
  cannot be unlinked; retained invoice and medical-report protection relations preserve
  the association when mutable links are removed. Canonical stored bytes remain
  protected while a held alias points to them.
- Serializes reference creation/removal, hold operations, and retention decisions with
  the shared tenant document-graph advisory lock. Purge first writes a durable intent,
  removes canonical bytes, then records `purged_at`; failed removals retain the intent
  for retry. A new hold cannot claim bytes after purge intent is committed.

Migration `000087_document_reference_guard` adds the reference and target-person
guards, persistent protection relations, and shared advisory-lock checks. Migration
`000088_document_deletion_intent` adds `purge_pending_at` and its partial retry index.
The migration source is present under `db/migrations`; this report does not assert
that either migration has been applied to the deployed database.

Focused native regressions are in
[`legalhold_integrity_native_test.go`](../../internal/document/application/legalhold_integrity_native_test.go)
and [`legalhold_authority_service_test.go`](../../internal/document/application/legalhold_authority_service_test.go).
They cover person and organization aggregate scope, replay, canonical aliases, blocked
unlink operations, retained protection edges, retryable store/final-commit failures,
the hold-after-purge-intent race, and refusal to roll back an unfinished purge intent.
The required-live integrated log and `.exit` receipt,
`tmp/full-acceptance-20261110/project-document-integrated.log` and
`project-document-integrated.exit`, record 58 top-level / 87 including-subtest tests,
zero failures and zero skips, against isolated PostgreSQL `56432`, MinIO `19000`, and
ClamAV `13310`, with the required-live flag set. `TestEicarAgainstLiveClamAV` passed
in 5.28 seconds. The suite's cleanup logs report all owned object keys absent. This
closes the local required-live integrated-suite gap; it does not assert deployment
migration/readback or hosted acceptance.

Root's `project-retention-crossmodule` native run passed 16 top-level / 43 including
subtests across four packages with exit code 0. The selected cases cover migration
000087/000088 upgrade and refusal paths,
both real writer-lock orderings against purge, held billing allocations and held-person
pending references, invoice attachment/source authority, request-context refresh after
graph-lock wait with a one-connection pool, and native startup owner behavior. Receipt:
`tmp/full-acceptance-20261110/project-retention-crossmodule.log` and `.exit`. The broader native project-retention regression campaign has now completed: 224 top-level / 402 including subtests, PASS, zero failures and zero skips. Package timings recorded in its receipts are billing 771.490s, identity/app 192.737s, identity/pg 24.492s, provision 5.552s, and accommodation .219s. These broader local results supplement, and do not replace, the targeted receipt above. Local P0 implementation and verification are complete; deployment migration/readback and hosted acceptance are not. The Go 1.27.2 run used schema 000088 and predates the current fiscal migration 000089; it is not evidence for the newer migration state.

## Live scanner and object-store evidence

`tmp/full-acceptance-20261110/project-live-s3.log` with its `.exit` receipt records
the object-store package passing all five tests against the isolated live S3-compatible
service, including a real round trip, context-aware streaming, presign expiry/refusal,
missing objects and invalid options. The `.exit` receipt is `0`.

The live clamd address portability correction is in
[`clamd_test.go`](../../internal/platform/antivirus/clamd_test.go):
`KAPSORA_CLAMAV_ADDR` selects TCP when present; otherwise the existing
`CLAMD_SOCKET`/default Unix socket behavior remains. Setting
`KAPSORA_TEST_REQUIRE_LIVE_DOCUMENT_SERVICES=1` makes a failed live ping fail the test
instead of skip. On 2026-11-11, `go test ./internal/platform/antivirus -count=1 -v`
with `KAPSORA_CLAMAV_ADDR=127.0.0.1:13310` and the required-live flag passed 4/4,
including clean bytes and EICAR detection. The test verifies that a signature version
is reported; the observed database was older than seven days. This demonstrates the
client's protocol/verdict behavior against that daemon, not current production signature
freshness or production antivirus acceptance.

The integrated document suite also passed the live MinIO and clamd/EICAR cases. Together
with the live S3 package run, the four previously outstanding local profile checks are
now exercised in isolated services. These local results close that local verification
gap; three S3 and one MinIO/ClamAV deployment-profile checks remain required before
claiming deployed profile acceptance.

## P1 and P2 status

P1's telemetry and import-apply foundation is verified locally in
[the telemetry report](project-telemetry-verification-20261111.md): telemetry package
6/6 in 8.320 seconds; the disposable five-flow import-apply rehearsal completed 16/16
k6 checks in 33.607 seconds, with exact import apply reconciliation; the final Node
model/preflight set passed 22/22; scoped pinned lint passed. These do not establish
capacity. The 5,200-context setup requires a distributed generator/session topology;
the current runner's own mandatory pacing guard refuses cases whose setup delay reaches
the 30-minute budget. Dataset/session provisioning, measured capacity, and server-side
host/lock evidence remain open.

P2's finite security-category mapping is complete within the boundary of
[the security closure review](project-security-closure-20261111.md). It found no new
confirmed bypass in the reviewed paths. It is not external penetration testing or
release-wide acceptance. The external test, four deployed storage/scanner profile
checks, unknown HR/policy/webhook contracts, and institutional/customer acceptance
remain separate gates. Existing M8 fiscal/vendor/source exclusions are unchanged.

## Current gate

The Go toolchain security checkpoint separately pinned Go 1.27.4, ran a fresh vulnerability scan with zero reachable findings and ten module-only findings, and passed a local API build. The previously prepared retention rc1 package uses Go 1.27.2, is obsolete, and was never uploaded. `20261111-demo-closure-rc2` remains the active hosted release; a replacement release is pending a new build/readback. See [toolchain security gate](project-toolchain-security-20261111.md). These facts do not establish deployed acceptance.


P0's focused code, required-live document run, targeted cross-module run, and broad native
project-retention regression are recorded above. This closes local code/test verification for the listed paths. Deployment
migration/readback remains pending; do not claim deployed retention/scanner acceptance
without the applicable deployment receipt.
