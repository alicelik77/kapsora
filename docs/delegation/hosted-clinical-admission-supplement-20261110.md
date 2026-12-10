# Hosted plan, rule and clinical supplement — 2026-11-10

## Final RC8 outcome — 2026-11-11

The owned inpatient flow and read-only reconciliation described below are complete. The admission/extension/discharge/claim receipt is `tmp/hosted-owned-inpatient/receipt.json` (20 granted, 18 available, 0 reserved, 2 consumed; invoice-ready). The final owned-account and room-capacity reconciliation is `tmp/hosted-owned-supplement-reconciliation/receipt.json`; all four account ledgers reconcile with zero reserves/expired balance and both room nights are capacity 1, held 0, available 1. Runner logs: `tmp/full-acceptance-20261110/hosted-owned-inpatient-rc8-continuation.log` and `hosted-owned-supplement-reconciliation-rc8-cooldown.log`; failures are retained. The live RC8 status is in `tmp/bioindex-deployment/completion-rc8-staging-live-check.json`. The prepublish publisher GET response was not separately persisted; see the evidence limitation below. The finite A01–A18 crosswalk is [here](customer-test-validation-20261111.md).

The preparation and pending statements in the historical sections below describe earlier checkpoints; they are superseded by this final RC8 outcome.

## RC8 hosted completion — 2026-11-11

The active release check at 2026-11-10 22:14:00 UTC confirmed `20261111-completion-rc8`, health `ok`, readiness `ready`, demo password mode, all three app assets matching the release, and `restartRequired: false`. Receipt: `tmp/bioindex-deployment/completion-rc8-staging-live-check.json`.

The owned inpatient packet finished on the **same** synthetic program, NIGHT service, 20-unit plan, and 750 TRY exact-service contract version created in the first RC6 attempt. The distinct contract publisher published that version on RC8. The test reached the selector only after its publisher GET, exact price-item inspection and publish calls succeeded; its failed RC8 receipt did not separately persist the prepublish GET response, so that particular evidence is execution order plus stage reached, not an independently captured response body. The final publisher read receipt records the already published version and the exact 750 item. The RC8 backoffice selector showed the owned service on desktop and 390×844 phone after reload. One controlled 412 response tested the refresh affordance; `serverConflictProof: false` and `serverMutation: false` explicitly mark this as UI-only injection. The subsequent selector PUT and clinical/ledger requests were unmocked.

The fresh owned person received an inpatient admission for five estimated days, an approved three-day extension, and an early two-day discharge. Six days were released. The provider claim was approved and invoice-ready. The final account is exactly 20 granted, 18 available, 0 reserved, 2 consumed. Evidence: `tmp/hosted-owned-inpatient/receipt.json`, `tmp/full-acceptance-20261110/hosted-owned-inpatient-rc8-continuation.log` and `.exit`. Earlier RC6, RC8 route-injection, and RC8 numeric-wire assertion failures remain in `tmp/hosted-owned-inpatient/receipt-rc6-failed.json`, `receipt-rc8-ui-failed.json`, and `receipt-rc8-resume2-failed.json`. Each retry resumed existing IDs; none created a second inpatient program or stay.

The read-only reconciliation passed for the prior owned outpatient account (20/19/0/1), clinical plan (20/20/0/0), money plan (1234.5/1234.5/0/0), and inpatient account (20/18/0/2), checking full ledger sums and zero expired balance. The earlier owned room booking and waitlist remain cancelled; both booked nights show capacity 1, held 0, available 1. The inventory API includes the query `to` date, so the unallotted exclusive booking end date was separately checked at 0/0/0. Evidence: `tmp/hosted-owned-supplement-reconciliation/receipt.json` and `tmp/full-acceptance-20261110/hosted-owned-supplement-reconciliation-rc8-cooldown.log`/`.exit`. The initial inclusive-boundary assertion failure and a temporary 429 login response during parallel role replay remain preserved in `tmp/hosted-owned-supplement-reconciliation/receipt-rc8-boundary-failed.json` and `receipt-rc8-login429-failed.json`; the normal cooldown retry passed. Published owned configuration and prior lodging fixtures were retained.

The sections below describe the earlier RC2/RC6 preparation and are retained as historical checkpoints.

## Environment and ownership

The hosted runs targeted the active `bioindex.net` RC2 API and browser with unique synthetic codes and persons. Secret runtime values remained in `tmp/full-acceptance-20261110/runtime.secret.json`; this document records only evidence locations. Existing published contracts and shared tariff rows were not edited. Playwright receipts contain owned object IDs and operation results, not credentials.

## Completed hosted flows

| Flow | Evidence | Result |
|---|---|---|
| Fresh program and MONEY plan: maker submits, self publish refused, distinct publisher step-up and publish, fresh person enrollment with 1234.50 wallet | `tests/e2e/hosted-plan-supplement.spec.ts`; `tmp/full-acceptance-20261110/hosted-plan-supplement-retry.log`; `tmp/hosted-plan-supplement/plan-maker-checker-receipt.json` | PASS |
| Unique DOCUMENT rule: provider staff draft read refused; author creates/tests; self publish refused; distinct approver step-up/publishes; content hash recorded | `tests/e2e/hosted-rule-supplement.spec.ts`; `tmp/full-acceptance-20261110/hosted-rule-supplement.log`; `tmp/hosted-rule-supplement/receipt.json` | PASS |
| Fresh HEALTH SESSION plan, explicit PHYSIO_SESSION service-to-entitlement mapping, maker/checker publish, member enrollment with 20 units | `tests/e2e/hosted-clinical-plan-supplement.spec.ts`; `tmp/full-acceptance-20261110/hosted-clinical-plan-mapped-retry.log`; `tmp/hosted-clinical-plan-supplement/plan-maker-checker-receipt.json` | PASS |
| Standard outpatient: fresh person, provider staff request, medical review, authorization, case/encounter/diagnosis/close, provider claim and invoice-ready continuation; available 20→19, reserved 0, consumed 1 | `tests/e2e/hosted-standard-outpatient-supplement.spec.ts`; `tmp/full-acceptance-20261110/hosted-standard-outpatient-mapped.log`; `tmp/hosted-standard-outpatient-supplement/receipt.json` | PASS |

The UI plan editor carries TRY currency into SESSION despite hiding its currency field. The synthetic test cleared the value before changing the unit. The parent was notified for a separate UI fix.

## Inpatient admission prerequisite and implemented fix

Read-only hosted catalog evidence in `tmp/full-acceptance-20261110/hosted-inpatient-tariff-readiness-retry.log` and `tmp/hosted-inpatient-tariff-readiness/receipt.json` found a hospital provider profile but no `INPATIENT_DAY` definition. The admission service already accepted a per-program tenant selector in application code, but there was no supported HTTP/UI route to configure it. A unique `ACCEPT_INPATIENT_<suffix>` service and tariff can avoid changing shared pricing only after the selector is exposed.

The new selector uses `GET/PUT /api/v1/admin/programs/{programId}/admission-service`. Both tenant-scope `program.manage` and `platform.tenant_settings.manage` grants are required in backoffice; PUT also requires fresh step-up, strong whole-map `If-Match`, and an idempotency key. It validates that the service is active, HEALTH, DIRECT, NIGHT, and provider-required; a tenant row lock and ETag prevent another program's mapping from being lost. The backoffice program detail shows eligible catalog services and configures the owned program.

After the tenant row lock, an identity authority port locks and rechecks the active tenant, current browser session, active membership and both correlated tenant grants against the database clock. Stored-result replay applies the same recheck with step-up. These checks prevent a request context captured before a lock wait from authorizing a later write or cached replay after revocation or tenant suspension.

| Local verification | Result |
|---|---|
| `tmp/admission-selector-service-test.log` | PASS: authority, step-up, whole-map stale/no-overwrite using disposable PostgreSQL |
| `tmp/admission-selector-http-test.log` | PASS: HTTP grant/app/step-up denial, unknown service 422, ETag update/stale 412, stored replay gate denial after authority loss |
| `tmp/admission-selector-security-final.log` | PASS: native current grant, step-up and revoke-while-session-lock-wait authority checks; application and HTTP selector reruns |
| `tmp/admission-selector-inactive-tenant.log` | PASS: suspended tenant cannot configure selector |
| `tmp/admission-selector-final-failclosed.log` | PASS: missing identity authority fails closed, then configured selector behavior remains valid |
| `tmp/admission-selector-identity-final.log` | PASS: active-tenant, current-session and grant recheck after the final authority edit |
| `pnpm exec tsc -p web/apps/backoffice/tsconfig.json --noEmit` | PASS |

Hosted inpatient admission, extension, early discharge, claim and exact unit ledger **remain pending** until this route reaches the active hosted build and a uniquely coded service, plan mapping and explicitly isolated tariff are created through supported APIs. This packet does not classify the prior local inpatient result as hosted evidence or treat A10 as complete.

### RC6 owned inpatient run handoff

Root uploaded and verified the RC6 package, but the latest active-release read at 20:01 UTC still reported RC2. An operator restart and active release/assets/health verification remain prerequisites. Run the following only after root confirms RC6 is active and S2's hosted onboarding packet is finished; both packets mutate the same DEMO_A tenant and are serialized. The secret runner adds credentials without printing them.

```powershell
$env:E2E_HOSTED_OWNED_INPATIENT = '1'
python tmp/full-acceptance-20261110/run.py hosted-owned-inpatient-rc6 pnpm exec playwright test --config tests/e2e/playwright.config.ts --project chromium tests/e2e/hosted-owned-inpatient.spec.ts
Remove-Item Env:E2E_HOSTED_OWNED_INPATIENT

$env:E2E_HOSTED_OWNED_RECONCILIATION = '1'
python tmp/full-acceptance-20261110/run.py hosted-owned-supplement-reconciliation-rc6 pnpm exec playwright test --config tests/e2e/playwright.config.ts --project chromium tests/e2e/hosted-owned-supplement-reconciliation.spec.ts
Remove-Item Env:E2E_HOSTED_OWNED_RECONCILIATION
```

The first test writes `tmp/hosted-owned-inpatient/receipt.json` and the runner writes `tmp/full-acceptance-20261110/hosted-owned-inpatient-rc6.log`/`.exit`. It creates a uniquely coded NIGHT service, program, plan and exact-service contract with price 750 through separate publishers, sets the admission selector through the actual backoffice page, then creates a fresh person and tests admission, extension, early discharge, claim and 20 → 18 available / 0 reserved / 2 consumed. Desktop and 390×844 phone reload check the selector. Its one injected 412 is a **controlled UI-only response** used to check the refresh affordance; the receipt explicitly marks `serverConflictProof: false` and `serverMutation: false`. The subsequent selector save and all pricing/clinical/ledger assertions are unmocked.

After it passes, the read-only reconciliation test writes `tmp/hosted-owned-supplement-reconciliation/receipt.json` and runner log/exit of the same stem. It compares the earlier owned outpatient, clinical-plan and money-plan accounts plus the new inpatient account to their complete ledger sums and exact expected balances, then checks the earlier owned room slice at capacity 1, held 0, available 1 for both nights with cancelled booking/waitlist. Published configuration fixtures are intentionally retained; this check creates none. Both new specs passed targeted TypeScript, ESLint, Prettier and Playwright discovery before activation, which is preparation rather than hosted evidence.

## Lodging native regression

`tmp/hosted-supplement-lodging-local.log` passed five top-level native tests covering penalized cancellation, stale quote, concurrent last-room holds, waitlist order, and hold release/expiry/rejection/pending cancellation. These use isolated local DB fixtures; hosted A12/A13 supplementary mutations are not asserted here.

`tmp/hosted-supplement-lodging-completion-local.log` adds four fresh native PostgreSQL passes: a three-night stay on a two-night entitlement freezes total 3000/payer 1800/member 1200 and reserves only two units; a partially approved penalized cancellation keeps its frozen fee; an unaccepted waitlist offer expires, frees its hold and requeues behind the next person; and no-show reporting costs nothing until a separate reviewer confirms it, then consumes the defined nights and releases the room. Tests use controlled native clock/expiry rows rather than waiting overnight.

## Hosted owned-room contention supplement

`tests/e2e/hosted-owned-room-contention.spec.ts` passed on RC2 (`tmp/full-acceptance-20261110/hosted-owned-room-contention-pass.log`, receipt `tmp/full-acceptance-20261110/owned-room-contention.json`). A provider reservation actor created a unique property and room type under its existing provider organization, copied the already contracted lodging service definition, and allotted exactly one room for a unique 2026-12-20 to 2026-12-22 slice. Two eligible cohort persons received quotes before booking. The first hold occupied both nights; a second person's hold was refused `ROOM_UNAVAILABLE` (409); each inventory day showed capacity 1, held 1, available 0. The second person joined the property-scoped waitlist once and cancelled it. The first hold was released, and both days returned to capacity 1, held 0, available 1. No shared allotment or contract price was edited. This provides hosted A13 contention and queue join/cancel evidence; offer/accept and natural no-show still require separate proof.
