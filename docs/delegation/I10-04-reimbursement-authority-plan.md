# I10-04 reimbursement authority and receipt plan

Date: 2026-10-15. Planning owner: Astra. Integration owner: root. Status: COMPLETE for
this bounded local reimbursement authority slice; shared lifecycle closeout is verified.

## Purpose and release gate

The local reimbursement authority and idempotent receipt review followed the accepted
settlement verification. Root released this work at 08:55. The independent authenticated
review reproduced the red behavior before implementation; focused regressions and the final
native suite then passed. Root verified the safe demo reload and stopped the owned disposable
database after confirming no other clients or test databases remained. Detailed evidence is
in the [reimbursement report](I10-04-reimbursement-authority-report.md).

Start with failing authenticated regression coverage for mixed grants, malformed or missing
permission provenance, resource ownership, and stored-result replay. Implement only after
the red behavior is confirmed. Keep settlement work frozen during this slice unless root
explicitly revises the boundary.

## Authorization contract

| Operation | Permission and resource scope |
| --- | --- |
| Member create/submit reimbursement | `service_request.create`, exact `PERSON` scope; same permission for both operations |
| Member own reads | `service_request.read`, exact `PERSON` scope |
| Finance reimbursement list/detail/decision | `claim.financial.review`, valid `TENANT` or stored-provider `ORGANIZATION` scope |
| Finance payment record | `settlement.record_payment` or `claim.financial.review`, each checked independently against the reimbursement provider |
| Detail | Authorized member-own OR finance permission/provider scope |
| `/me` | Personal scope only |

Request filters may narrow access the caller already has; they cannot grant another person
or provider. Lists must apply the authorized person/provider scope before pagination. Missing
or malformed provenance fails closed. Application methods and typed repository/SQL access
must enforce the person/provider alternatives rather than relying only on flat scopes.

Creation receipts remain bound to the person on the immutable original service request,
including when the command body omits `personId` or the caller's current identity binding
changes. Each of the four write receipts must recheck the current permission and resource
grant before returning the stored result. After a grant is restored exactly, replay returns
the original result without duplicating wallet, claim, payment, audit, or outbox effects.

Preserve maker/checker rules, money and state transitions, encrypted data and IBAN masking,
existing refusal codes, and middleware freshness after waiting for an idempotency lock. Do
not add a `claim.review` condition or change the public API schema.

## Work and acceptance

1. Independent Sol: add a new authenticated regression in
   `cmd/api/reimbursement_authority_review_test.go`; demonstrate red behavior first and
   cover member/provider mixed grants, list filtering before pagination, `/me`, all four
   write receipts, revocation/restoration, and duplicate-effect counts.
2. Sol implementation: update reimbursement application authority, ports and stored-result
   gates, repository/SQL and generated code, HTTP handling, and the four route wirings in
   `cmd/api/main.go`. Keep scope limited to reimbursements.
3. Root: coordinate any fixture/seed changes, check sqlc no-drift, run native affected
   tests, scoped vet and pinned lint, review the final diff, and manage only disposable
   test data. Keep settlement verification as a prerequisite and preserve the dirty tree.
4. Record measured findings and remaining boundaries in the reimbursement report after
   verification. No full security or pilot admission claim follows from this local slice.

## Explicit boundaries

No migration, public API schema change, new bank-specific policy or activation, durable
seed, live financial command, browser test, external penetration test, or deployment is
included. Full security review and pilot admission remain unclaimed.
