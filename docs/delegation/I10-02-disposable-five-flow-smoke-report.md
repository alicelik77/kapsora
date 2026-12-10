# I10-02 disposable five-flow smoke — 10 November 2026

The five existing k6 workflows completed against a private PostgreSQL test database and an in-process panel on an ephemeral loopback port. The database was created and dropped by `dbtest`; no durable demo, hosted target or customer data was used. This is **functional smoke evidence only**, not capacity or latency acceptance.

## Final-source receipt

- Command: import the existing local test environment with `. scripts/native/_common.ps1; Import-DotEnv`, set `KAPSORA_RUN_LOAD_SMOKE_TEST=1`, then run `go test -timeout 20m ./internal/app/server -run '^TestDisposableFiveFlowLoadSmoke$' -count=1 -v`.
- Aggregate: ignored `test-results/load/disposable-smoke-kapsora_test_a0c2aafa.json`, generated 2026-11-10 00:52:25 UTC. Process exit 0, `processTimedOut=false`, `functional_smoke_only`, all five workloads covered and none omitted.
- Each of read, draft-write/cancel, eligibility, hold/release and import stage/validate/cancel completed once. Checks: 15 passed, 0 failed. Cleanup failures: 0. Exact reconciliation failures: 0. Unexpected responses: 0. Three account contexts authenticated; one login `429` was recovered through bounded `Retry-After` before any workflow mutation. The run made 25 HTTP requests over 19.18 seconds.
- The aggregate records fixture SHA-256 `d1aa7dbd0c7b7e4a941b97cef5284cf546daae942b31c9497f882c5186ff09fa` and workload SHA-256 `c706fd829d0310408e61c0622546fa65feb7a0af474f8861c44895c03febe2e8`. Git revision was `abf393fe961e8107ec67a0df9cb29efe7ab41ad8` with a dirty working tree; the hashes identify the exact harness inputs. The report contains no password, database URL, resource URL or cookie/CSRF value.

## Corrections verified

- Preparation now requires the explicit disposable marker. Mutating smoke rejects a `local` fixture; full load still requires a designated `dedicated-load` fixture and all five workloads.
- The staged CSV leaves optional `employee_no` blank because the provisioned baseline catalog does not contain `EMPLOYEE_NO`. An earlier private run had 5 invalid rows; the final run reconciled all 5 generated rows as valid and cancelled the batch without apply.
- Import validation checks expected row count against `rowCount`, `counters.valid`, `counters.invalid` and `counters.conflict`. Draft and hold cleanup and exact balance/inventory snapshots remain enforced.
- Login setup honors a bounded server `Retry-After`; a known session is logged out if later authentication setup fails. The k6 child has a five-minute smoke timeout or a 46-minute load timeout. A failed process without k6 summary receives a minimal aggregate receipt with input hashes and exit status.
- Report output now checks lexical and physical containment and rejects a symlinked leaf. A controlled in-workspace junction under `test-results/load` pointed outside that directory; the guard rejected a nested output path before creating its target subdirectory. The existing report directory is ordinary, without a reparse point.

The controlled junction probe remains as an empty ignored test artifact. Automatic approval review blocked its cleanup command; no deletion was performed. It does not affect the guard result or the smoke receipt.

`node --test tests/load/model.test.mjs` passed 17/17. The opt-in Go test passed in 25.56 seconds after the final timeout alignment; without the opt-in variable, the test skips. JavaScript syntax and `git diff --check` passed.

## Open acceptance

The disposable demo did not have a ClamAV readiness dependency, so the smoke checked initialized demo API capability and records `serverReadinessVerified=false`. Import apply and an HR/policy adapter remain outside this workload. No 1,000,000-beneficiary or 10,000,000-record dataset, 5,000-member/200-staff session model, 300 RPS measured load, server pool/lock/resource telemetry, notification enqueue or outbox-age evidence was established. The full I10-02 thresholds and capacity exit remain open.
