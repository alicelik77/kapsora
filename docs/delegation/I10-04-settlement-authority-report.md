# I10-04 settlement authority evidence

Date: 2026-10-15. Status: COMPLETE for the bounded local settlement authority slice;
shared lifecycle closeout is verified.

## Authorization behavior

Settlement authority is derived from the permission-specific scope provenance in
`RequestContext`. Reads use `settlement.read`; approve and cancel use
`settlement.approve`; payment recording accepts `settlement.record_payment` or
`settlement.approve`, with each alternative checked independently against the target
provider. This prevents a broad flat organization scope or an unrelated permission from
granting access to a settlement. Missing permission, absent or malformed scope, PERSON
scope, and invalid tenant or organization scope fail closed. Foreign settlement detail and
payment-record lookups resolve as not found, and restricted lists omit foreign rows.

Stored approval, cancellation, and payment receipts are checked against current permission
and provider scope before replay. The command result can be returned under its own valid
command permission without requiring a separate read grant. The change leaves reimbursement
authority and the trusted internal event path outside this slice.

The implementation is in `internal/billing/application/settlement_authority.go`, the
settlement and payment application methods, `internal/billing/application/stored_result_authority.go`,
HTTP stored-result gates and `cmd/api/main.go` route wiring. The authenticated integration
regression is `cmd/api/settlement_authority_review_test.go`.

## Regression coverage and independent review

Application regressions exercise mixed grants where flattened scopes include both providers
but each permission applies to a different provider, independent evaluation of the two
payment alternatives, and malformed or missing permission provenance. The latter checks
detail, list, payment-record list, and payment command denial without financial effects.
The authenticated HTTP review covers cross-provider and cross-tenant lookups, filtered list
disclosure, approval/cancellation/payment command behavior, current-grant receipt replay,
and absence of duplicate financial, audit, or outbox effects. It also checks app selection
and confirms that a command grant does not imply read access.

The independent authenticated HTTP review found no material issue in the final code. Its
initial red run exposed a cross-provider settlement detail returning 200 where 404 was
expected; after correction, the final authenticated regression passed.

## Seed permission-scope fixture

The seed RequestContext fixture now recognizes `settlement.read`,
`settlement.approve`, and `settlement.record_payment` as billing permissions when
building tenant and organization permission scopes. The authority test includes those
three permissions and checks that a read-only context does not receive approval or
payment-record permission.

## Measured verification

- Initial focused run, before adding the three constants to the seed permission whitelist:
  `go test ./cmd/seed -run '^TestDemoBillingCallersCarryExplicitOperationScope$' -count=1`
  failed for both provider and tenant contexts at `settlement.read` because the
  permission had no operation scope.
- After the whitelist and test updates, the same command passed (`ok`, 0.210s).
- No durable seeder was run and no database was accessed for this check.
- Focused application finance/invariant tests passed (103.639s).
- Mixed-grant and malformed/missing-provenance application regressions passed (7.592s).
- The final authenticated mixed-grant and receipt regression passed (4.45s).
- Initial pinned lint found two obsolete, unused flattened-scope helpers: `scopeOf` in
  `internal/billing/application/ports.go` and `checkProviderScope` in
  `internal/billing/application/service.go`. Root verified with `rg` that neither had
  callers, removed those helpers and the now-unused `identity` import, and applied gofmt.
- Retried pinned lint for the four affected packages: exit 0, zero issues.
- `go vet` for the same four packages passed after the helper removal.
- `go build -o tmp/i10-04-settlement-authority/api-verified.exe ./cmd/api` passed.
- Final native affected-suite result: billing/application 121 top-level tests, 142 including
  subtests, passed in 484.392s; `cmd/api` 13 top-level, 27 including subtests, passed in
  46.268s; billing/http 3 top-level passed in 0.178s; `cmd/seed` 19 top-level, 34 including
  subtests, passed in 44.825s. Across packages: 156 top-level tests, 206 including subtests,
  zero failures, zero skips, exit 0.
- Root's final test receipts are `tmp/i10-04-settlement-authority/receipt.json`,
  `tmp/i10-04-settlement-authority/tests.jsonl`, and
  `tmp/i10-04-settlement-authority/source-hashes.json` (14 source files).
- The safe local demo reload completed at 2026-10-15 06:18:01Z (09:18:01 Europe/Istanbul):
  API, Admin, Provider and Member checks passed; owned job listeners were verified; native
  PostgreSQL 5432, MinIO, ClamAV and Mailpit process IDs were unchanged. No seed or migration
  was run. Entry: `http://127.0.0.1:5181/`; receipt:
  `tmp/i10-04-reimbursement-authority/reload.json`.
- Cleanup completed at 2026-10-15 06:18:17Z (09:18:17 Europe/Istanbul): zero other clients
  and zero remaining test databases were present before stopping root-owned PostgreSQL
  56432; its listener is now stopped. API/UI readiness returned 200 and durable PostgreSQL
  5432 remains listening. Receipt: `tmp/i10-04-reimbursement-authority/cleanup.json`.
- The final receipt was updated and all 17 source hashes still match. No live financial
  command, durable seed, or migration was run.

## Security and pilot boundaries

No full security or pilot admission claim is made. Manual screen checks remain deferred
until the evening, as specified in the plan.

This closes only the bounded local settlement authority slice. WP-I10-04 remains ACTIVE for
the wider threat review and pilot findings; full security completion, external penetration
testing, pilot admission, and manual screen checks remain open. The reimbursement authority
slice is also complete; see its [plan](I10-04-reimbursement-authority-plan.md) and
[report](I10-04-reimbursement-authority-report.md).
