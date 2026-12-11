# I10-04 reimbursement authority evidence

Date: 2026-10-15. Status: COMPLETE for the bounded local reimbursement authority slice;
shared reload and cleanup lifecycle is verified.

## Scope and authority contract

This slice checks reimbursement permission handling, its member service-request access
paths, and idempotent receipt replay; it does not establish authority correctness across the
service-request module. Member create/submit operations use `service_request.create` with
an exact `PERSON` grant; own reads use `service_request.read` with an exact `PERSON` grant.
Finance list, detail and decision operations use `claim.financial.review` with valid
`TENANT` or stored-provider `ORGANIZATION` provenance. Payment recording accepts
`settlement.record_payment` or `claim.financial.review`, evaluating both permissions
independently against the reimbursement provider. Detail permits the authorized member-own
or finance path; `/me` remains personal-only.

Filters may narrow existing authority but cannot expand it. Lists must apply authorized
person/provider scope before pagination. Missing or malformed provenance fails closed.
Application methods and typed repository/SQL access must preserve these predicates. A
creation receipt remains bound to the person on the original immutable service request,
even if the body omits `personId` or the caller's current identity binding changes. All four
write receipts must check current permission/resource authority before replay; restored
exact authority returns the original result without duplicate wallet, claim, payment, audit,
or outbox effects.

Preserve maker/checker, money and state transitions, encrypted data and IBAN masking,
existing refusal codes, and current middleware freshness after waiting on an idempotency
lock. No new `claim.review` condition or public API schema change is in scope.

## Findings and fixture work to date

The independent authenticated pre-fix regression reproduced a cross-provider reimbursement
detail disclosure: a request for another provider's reimbursement returned HTTP 200 where
404 was expected. The final authenticated regression passes after the correction. The
reviewer also found the finance list path ORed member person scope into finance scope; it was
corrected with explicit `OwnOnly` mode, finance-only default behavior, and updated direct
member callers. The strict list authority and member regression passed after that review fix.

The seed provenance authority test also exposed missing fixture scopes: `claim.financial.review`
lacked `TENANT`/`ORGANIZATION` provenance and `service_request.read` lacked `PERSON`
provenance. Root updated the seed permission whitelist and `rcPerson` fixture to include
service-request read/create grants at `PERSON` scope, converting inherited billing scopes
to `PERSON` to prevent a member context from carrying tenant-wide finance authority. A new
test checks exact person binding, absence of an unintended sibling permission, and that a
PERSON grant cannot become TENANT finance authority. The first retry encountered a transient
compilation failure while generated SQL code was being updated; the focused seed test then
passed. Two test-fixture-only corrections to restore authority during replay setup were made
before the final green run; they were not runtime failures.

One separate linkage observation is recorded for scope clarity: the database permits a
duplicate-reference link to point across provider/person boundaries, while the current API
create path does not set `DuplicateOfID`. This was not reproduced as a route exploit and is
excluded from this slice; it is not represented as a security finding or as verified safe.

## Verification status

- Seed permission provenance regression passed after fixture updates (0.251s).
- Focused application authority regressions passed (7.560s).
- Existing reimbursement invariants passed (96.657s) before the finance-list review fix.
- Strict list authority and member regressions passed after the review fix (10.080s).
- Final authenticated regression passed (3.88s). It exercised an actual PostgreSQL lock
  wait: an uncommitted delete held the exact submit receipt; `pg_blocking_pids` confirmed
  the wait; PERSON authority was expired while the request waited; after rollback the
  request was denied. Restoring valid authority allowed exact replay without duplicate
  effects. All four receipt paths, permission/resource scopes and replay behavior passed.
- The five-package scoped `go vet` passed; pinned lint reported zero issues; API build passed.
- sqlc v1.31.1 repeated generation across 62 files with no drift.
- Root recorded 17 source hashes in
  `tmp/i10-04-reimbursement-authority/source-hashes.json`.
- Final five-package native test suite passed: `billing/application` 123 top-level tests,
  155 including subtests, in 454.551s; `cmd/api` 14 top-level, 28 including subtests, in
  51.713s; `billing/http` 3 top-level in 0.193s; `cmd/seed` 20 top-level, 35 including
  subtests, in 60.477s. Across the five packages: 160 top-level tests, 221 including
  subtests, zero failures, zero skipped tests, exit 0. The postgres repository package
  compiled with `[no test files]`; this is a Go package skip event, not a skipped testcase.
- Root's suite receipt is `tmp/i10-04-reimbursement-authority/receipt.json`.
- Safe local demo reload completed at 2026-10-15 06:18:01Z (09:18:01 Europe/Istanbul):
  API, Admin, Provider and Member checks passed; owned job listeners were verified; native
  PostgreSQL 5432, MinIO, ClamAV and Mailpit process IDs were unchanged. No seed or
  migration was run. Entry: `http://127.0.0.1:5181/`; receipt:
  `tmp/i10-04-reimbursement-authority/reload.json`.
- Cleanup completed at 2026-10-15 06:18:17Z (09:18:17 Europe/Istanbul): zero other clients
  and zero remaining test databases were present before stopping root-owned PostgreSQL
  56432; its listener is now stopped. API/UI readiness returned 200 and durable PostgreSQL
  5432 remains listening. Receipt: `tmp/i10-04-reimbursement-authority/cleanup.json`.
- Final receipt was updated; all 17 source hashes still match. No live financial command,
  durable seed, or migration was run.

Root's retained disposable PostgreSQL instance is now stopped and cleanup is verified. Both
bounded local slices are complete. See the [reimbursement plan](I10-04-reimbursement-authority-plan.md)
for the detailed contract and acceptance work.

## Boundaries

This is local reimbursement authority work only. No durable seed, migration, public API
schema change, new bank-specific policy or activation, live financial command, browser test,
deployment, or external penetration test is included. Full security completion, parity,
and pilot admission remain unclaimed.
