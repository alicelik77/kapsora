# Synthetic matching 000096 review record — 2026-11-12

This is a review record for the implementation owned by the fiscal validation Sol agent. The independent reviewer was the fiscal inbox backend Sol agent; root also inspected the contract and integration. The implementer applied the fixes and ran the tests. This note does not describe self-review as independent approval.

## Reviewed scope and findings

The review covered the pure parser/matcher/generator in `internal/fiscal/matching`, the durable service in `internal/fiscal/application/synthetic_matching*.go`, migration 000096, and the native and composed API gates. The backend reviewer identified two concrete gaps:

1. Cohort list pagination originally took a raw `limit+1` page before source disclosure, so a hidden cohort could block later visible ones or affect cursor availability. List now scans bounded keyset batches, checks current source access for each cohort, and computes the cursor from visible rows only. A hidden-first/visible-behind native case passes.
2. Migration 000096 initially left cohort transition timestamps and run progress/provenance mutable under the application UPDATE grant. Database triggers now freeze provenance and terminal results, enforce monotonic progress, compare all category counters to append-only traces, and require every trace on completion. Native tests reject timestamp, category-counter, target and terminal-run tampering and resume a partial run.

Root's early review identified a candidate-edge collision case: an ambiguous source touches target T1/T2 while another source uniquely touches T1. The whole-cohort matcher now marks both sources ambiguous rather than publishing the second as unique. Root also required durable target/mapping rows to be read and hash checked at seal, chunk and completion, body-bound stored receipt source gates, and exact source/run composite foreign keys. Pure and native regressions cover these changes.

## Test receipts and boundaries

- Pure tests compare 1,000 generated sources with a separate sequence oracle: 960 exact matches, 20 ambiguous, 10 unknown provider, 10 unmatched. Mutation/order tests cover references, supplier, date, currency and decimal tails.
- A native 1,000-source run used the real document service upload, transfer, complete and scan workflow with a deterministic scanner that read every byte and returned a synthetic CLEAN verdict. Normal fiscal import, enrollment, seal and 50-source matching chunks produced 1,000 traces and zero false positives or false negatives against the independent per-sequence oracle. The test scanner is not ClamAV.
- Small native tests cover partial-run restart, current source denial, hidden list pagination, RLS, immutable target/cohort/run evidence and migration down/up roundtrip. Root reported a separate four-source authenticated API journey passing.
- Before/after test fingerprints hash sorted canonical tenant rows across tenant-scoped `billing` and `claim` tables, including allocation and settlement tables. The isolated test tenants have an empty financial baseline; the fingerprint comparison detects additions or edits in this finite fixture scope. No real billing or claim integration was exercised.

The synthetic matcher does not validate public tax rules or signer revocation and does not create or associate real invoices, claims, allocations or payables. The full 1,000-source native receipt and the four-source API receipt are separate workloads.
