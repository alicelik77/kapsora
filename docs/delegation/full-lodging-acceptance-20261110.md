# Synthetic lodging acceptance — 2026-11-10

## Hosted `bioindex.net`

The `ACCEPT_20261110_E8FB70F6` cohort has a newly created synthetic PERSON, enrollment, NIGHT wallet, and MEMBER login `accept.lodging.e8fb70f6`. The private manifest is `tmp/full-acceptance-20261110/cohort.json`; the member was bound offline with `tmp/full-acceptance-20261110/bind-member/main.go` after checking the exact production database, tenant, person, and enrollment. No existing account, seeded person wallet, room capacity, contract term, or payment was edited.

| Executed workflow | Result | Private evidence |
| --- | --- | --- |
| Provider desk search, three-night hold and release, waitlist join, idempotent replay and cancel; NIGHT wallet and inventory return exactly to baseline | **PASS**, browser-backed API, 1/1 | `lodging-provider-hold.json`, `lodging-provider-waitlist.json` |
| Sponsor HR reads fresh employee NIGHT balance; booking hold is denied 403 and balance stays unchanged | **PASS**, 1/1 | `lodging-hr-boundary.json` |
| Dual-role `staff.member`: own member profile works, other synthetic person's wallet is concealed 404; member booking and backoffice medical-review permissions remain scoped to their respective lenses | **PASS**, 1/1 | `lodging-dual-role-boundary.json` |
| Fresh MEMBER browser search and quote, receipt amount, hold, step-up confirmation, doctor approval, future free cancellation, same-day voucher, provider desk check-in and check-out, financial claim approval and invoice readiness | **PASS**, Chromium 1/1 in 22 seconds | `lodging-member-hold-1.json`, `lodging-member-hold-2.json`, `lodging-cancel.json`, `lodging-stay.json` |

The hosted UI case checked that the quote required zero member payment. It asserted three NIGHT reservations and room holds, their transition to confirmed occupancy, exact restoration after free cancellation, and RESERVE/RELEASE ledger net zero. The same-day stay consumed one actual night, returned the other two to available balance and inventory, and produced one claim financially approved and ready to invoice with zero member total. It also checked that this member could not search or read another fresh person's entitlement data. The app remained at its published inventory capacity throughout.

Retained hosted booking IDs: provider desk cancelled `01a1c643-8ad2-72bd-b211-fd8cbe6e3c31`; future member booking cancelled `01a1c66a-d1db-7fa2-ba09-aed9f1afe6d3`; same-day member stay completed `01a1c66a-e372-7d20-984c-47efc8f5bbb1`. Provider waitlist `01a1c643-8ea9-756e-94f8-67661a2a3b77` was cancelled. IDs and before/after assertions are journaled under ignored `tmp/full-acceptance-20261110/`.

## Isolated local breadth

An isolated migrated and demo-seeded database `kapsora_lodging_accept2_20261110` served the local API on 8090 and single-door UI on 5181. Its private fixture is `tmp/local-lodging-acceptance/cohort-v3.json`, with a different fresh PERSON-bound MEMBER login. The local browser run created and cancelled a future booking; it then confirmed a same-day booking. The first attempt stopped at a Turkish accessible-name matcher after confirmation, so `tests/e2e/local-lodging-resume.spec.ts` resumed **that same owned booking ID** and passed the voucher, desk check-in/out, wallet, inventory, ledger, and claim assertions. This is one completed combined workflow, not two independent full passes. Evidence: `tmp/local-lodging-acceptance/evidence/lodging-cancel.json` and `lodging-local-stay.json`. Local cancelled booking `01a1c65f-b672-7613-b70b-fc4db6402dca`; completed booking `01a1c65f-c47d-7b58-9546-77f5393740ed`.

The separate local capacity test used two other fresh synthetic people and a dedicated two-night, one-room date range. Simultaneous holds returned **201 and 409**; the losing person joined the waitlist; releasing the winner allowed the natural scheduler to offer that exact room; the loser accepted, received doctor approval, then cancelled free. The test restored both room nights to their baseline. **PASS**, Chromium 1/1 in 3.1 minutes. Evidence: `tmp/local-lodging-acceptance/evidence/lodging-capacity.json`; hold `01a1c664-bccc-7599-b15f-1ec36bd9bb3a`, waitlist `01a1c664-bcfb-7f14-9b5b-8c6b6db4186e`, offer `01a1c667-70c9-7c15-86bc-e43a094d58d0`.

Six targeted native accommodation tests passed (41.9 seconds): partially covered quote and reservation release, penalty preservation after partial approval, no-show cost isolation and rejected no-show bookability, and waitlist queue order. These are native policy tests, not additional hosted browser coverage.

Hosted browser spec: `tests/e2e/hosted-lodging-acceptance.spec.ts`. Local browser specs: `tests/e2e/local-lodging-acceptance.spec.ts`, `tests/e2e/local-lodging-resume.spec.ts`, `tests/e2e/local-lodging-capacity.spec.ts`. No local fixture was pointed at the hosted database, and the local stack remains available for the parallel health and inpatient acceptance work.
