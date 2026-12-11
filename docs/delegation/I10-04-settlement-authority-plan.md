# I10-04 local settlement and payment authority

Date: 2026-10-15. Planning/integration owner: root. Status: COMPLETE for this bounded local
settlement authority slice; shared lifecycle closeout is verified.

The owner requested continuation into the other master-plan tasks after local HF-01 L1-L9
and the October 15 hotel calendar check completed. This bounded slice executes the local
authorization review in WP-I10-04. Manual screen checks remain deferred to the evening.
It does not resume deferred ERP/fiscal integration, recovery, deployment or load testing.

## Contract and scope

Settlement and payment operations currently use flattened provider scopes, and their
idempotency routes do not apply the current operation/resource authority gates introduced
for invoices and batches. Reproduce mixed-grant and revoked-receipt cases before accepting
any correction. Use the existing RequestContext permission-scope provenance, not a new IAM
resolver, role grant or bank-specific condition.

| Operation | Authorizing permission |
| --- | --- |
| Settlement detail/list and payment-record list | settlement.read |
| Settlement approve/cancel and their stored receipts | settlement.approve |
| Record payment and its stored receipt | settlement.record_payment OR settlement.approve, retaining the existing alternative |

Each permission must carry its own well-formed TENANT or exact ORGANIZATION scope. The two
payment alternatives are evaluated independently against the target provider; possession of
one permission must not hide a valid grant of the other. Unrelated permissions cannot widen
scope or narrow a valid tenant-wide grant. Missing provenance, malformed scope, PERSON and
unsupported scope types fail closed. Active app, tenant and current grant resolution remain
binding. Foreign/unknown resource lookups remain indistinguishable (404); restricted lists
must not disclose foreign rows. A valid command need not have a separate read grant to
receive its own result. Preserve current business, step-up, maker/checker and financial rules.

Stored command responses must recheck current permission and provider authority before
returning the original response. A revoked grant cannot replay a receipt through unrelated
remaining authority; restoration allows exact replay without duplicate financial effects.
Do not rerun already-completed business transitions as receipt authorization.

Reimbursements, reports and all other module authority are outside this slice. Existing
worker event handling remains a separate trusted internal path. No new API schema,
migration, production activation, live financial command or durable fixture is planned.

## Work and acceptance

1. Sol implementation: affected settlement/payment application methods, current receipt
   gates, router wiring, focused application tests and exact trusted fixture provenance.
2. Independent Sol review: authenticated mixed-grant/read/command/replay regression in a
   separate test file; verify cross-app/provider/tenant boundaries and unchanged denials.
3. Root: provision/reuse only the owned temporary PostgreSQL instance, run red/green proof,
   affected tests, formatting, vet and pinned lint; resolve review findings, inspect final
   diffs, and stop the temporary database after confirming no remaining clients/test DBs.
4. Luna documentation: measured findings, fixes and verification in this package's report
   and current roadmap/handover status. Keep full security/pilot admission unclaimed.

Preserve the existing dirty working tree and live demo services/data. Tests use throw-away
databases only. No commit, push or deployment is included. Run focused checks first and
broaden only for changed/shared behavior or concrete failures.
