# Hosted reviewed onboarding and reimbursement handoff — 2026-11-10

Status: **completed on the RC6 host, 2026-11-11**. The original invitation was resumed after two harness failures; one recipient account and enrollment were created. The same member completed a reviewed reimbursement. The secret-free receipts are in `tmp/completion-20261110/hosted-onboarding-rc6-20261111-a5/`.

## Hosted completion receipts

- Run `ACCEPT_ONBOARD_207DA9E4`, person `01a1c756-2752-7c65-993c-4f0d1d834f98`, invitation `01a1c756-42b7-7bde-9e92-b94a5ff68beb`, enrollment `01a1c76f-f958-725c-a957-3027c26968d5`.
- `hosted-member-onboarding-completion.json`: real maker/checker UI, renewed manual handoff on the original invitation, public recipient acceptance, own-person and foreign-person boundaries, password change and old-password refusal, logout and restored login, ordinary detail/list proof absence, and fresh entitlement enrollment. Playwright passed (30.4 seconds).
- `hosted-reimbursement-acceptance.json`: same member submitted a scanned receipt and reimbursement; reviewer recorded payment. Request `01a1c770-6efe-78aa-b8e1-432ab7d4fe7e`, reimbursement `01a1c770-8276-7668-bbea-32e029a2345d`, claim `01a1c770-8dce-7801-99a0-ae89f9bd786e`. Terminal state `PAID`; Playwright passed (25.4 seconds).
- `readonly-final-audit.json`: tenant-scoped read-only transaction confirmed the invitation `ACCEPTED`, one accepted actor, one membership, one `MEMBER`/`PERSON` grant, zero foreign-person grants, one owned invitation, zero open invitations, and one run enrollment. Create/approve/accept audit counts are one each; handoff count is two because A3's proof was rotated after its browser assertion failed. Contact and delivery ciphertext were purged. Database-side checks found zero raw proof patterns in ordinary create/command receipts and audit detail.
- All three new-person wallets match their ledger sums, field by field. `HEALTH_MONEY`: 40000 total, 39874.50 available, 125.50 consumed, zero reserved/expired; `LODGING_NIGHT`: 10 total and available, zero reserved/consumed/expired; `PHYSIO_SESSION`: 20 total and available, zero reserved/consumed/expired. The reimbursement request has exactly one 125.50 `CONSUME` movement.

A1 created the invitation despite the first browser response appearing as a step-up challenge. A2's duplicate create returned a conflict without a new invitation. A3 reached manual handoff but failed while reading a browser response body after reload. A4 stopped before handoff on a resumed-list locator. A5 resumed the same invitation, rotated its proof, and completed acceptance. These were harness failures, not product failures; the final read showed no leftover open invitation or duplicate enrollment. The one-time proof was never written to a receipt.

## Prepared packet

- `tests/e2e/hosted-member-onboarding-completion.spec.ts`: fresh synthetic person, distinct reviewer fixture, real desktop maker/checker UI, manual handoff, recipient phone acceptance, own/foreign-person boundaries, password change/old-password refusal, logout, restored login, proof absence from ordinary list/detail, reload/context-clear, invalid email validation, then fresh reimbursement enrollment. The public invitation UI creates the recipient; the fixture creates only two isolated reviewers.
- `tests/e2e/hosted-reimbursement-acceptance.spec.ts`: run **after** the first packet writes its new cohort JSON. It drives the same newly created member through phone request/receipt/reimbursement and financial reviewer decision/payment, then checks the exact wallet ledger and terminal UI.
- `tmp/completion-20261110/provision-hosted-onboarding/main.go`: dedicated DEMO_A-only reviewer fixture. It requires explicit write/provision opt-ins, production mode, exact `boston.celikhost.com:5432/bioindex_net_kapsora`, target tenant check and a fresh manifest path. The private database URL uses `sslmode=require`; a read-only verification connected and read active DEMO_A. `sslmode=verify-full` failed with an untrusted CA, so the helper accepts the explicitly authorized `require` mode and records `tlsMode:"require", caVerified:false` in its secret-free manifest. No URL or password is logged.

Focused preparation checks passed: Prettier, ESLint, standalone TypeScript check and Playwright test discovery for the onboarding spec; `gofmt` and Go compile for the provisioning helper. These checks are not hosted acceptance.

## Exact launch sequence after RC6 activation

Use a fresh PowerShell session at the repository root. The commands load private values into environment variables without printing them. Keep the output directory private; do not attach browser error contexts or raw proof-bearing logs to the final report. Do not reuse an existing reviewer manifest or new-cohort path. The old cohort supplies only a known, already owned foreign-person ID.

```powershell
$runtime = Get-Content tmp/full-acceptance-20261110/runtime.secret.json -Raw | ConvertFrom-Json
$database = Get-Content tmp/full-acceptance-20261110/database.secret.json -Raw | ConvertFrom-Json
$plan = Get-Content tmp/full-acceptance-20261110/cohort-plan.json -Raw | ConvertFrom-Json
$prior = Get-Content tmp/full-acceptance-20261110/cohort.json -Raw | ConvertFrom-Json
$output = Join-Path (Get-Location) 'tmp/completion-20261110/hosted-onboarding-rc6'
New-Item -ItemType Directory -Force -Path $output | Out-Null

$env:KAPSORA_CHECK_DEMO_PASSWORD = $runtime.KAPSORA_CHECK_DEMO_PASSWORD
$env:KAPSORA_HOSTED_WRITE = '1'
$env:E2E_REAL_API = '1'
$env:E2E_EXISTING_UI_URL = 'https://bioindex.net'
$env:KAPSORA_ACCEPTANCE_OUTPUT = $output
$env:KAPSORA_HOSTED_COHORT = Join-Path $output 'hosted-member-onboarding-cohort.json'
$env:KAPSORA_COHORT_PLAN = (Resolve-Path tmp/full-acceptance-20261110/cohort-plan.json).Path
$env:KAPSORA_HOSTED_REVIEWERS = Join-Path $output 'hosted-onboarding-reviewers.json'
$env:KAPSORA_HOSTED_FOREIGN_PERSON_ID = $prior.health.personId
$env:KAPSORA_HOSTED_ONBOARDING = '1'

$env:KAPSORA_DATABASE_URL = $database.KAPSORA_ACCEPTANCE_DATABASE_URL
$env:KAPSORA_ENV = 'production'
$env:KAPSORA_HOSTED_ORIGIN = 'https://bioindex.net'
$env:KAPSORA_HOSTED_DB_HOST = 'boston.celikhost.com'
$env:KAPSORA_HOSTED_DB_NAME = 'bioindex_net_kapsora'
$env:KAPSORA_HOSTED_TENANT_ID = $plan.tenantId
$env:KAPSORA_PROVISION_ONBOARDING_REVIEWERS = '1'
go run ./tmp/completion-20261110/provision-hosted-onboarding

pnpm exec playwright test --config tests/e2e/playwright.config.ts tests/e2e/hosted-member-onboarding-completion.spec.ts --project=member --workers=1 --reporter=line
pnpm exec playwright test --config tests/e2e/playwright.config.ts tests/e2e/hosted-reimbursement-acceptance.spec.ts --project=chromium --workers=1 --reporter=line
```

The reviewer fixture and browser packet are stateful. If any step fails, preserve the first secret-free receipt and inspect owned IDs/status before replay. Do not rerun the provisioning helper against an existing manifest or infer success from a partial cohort.

## Local closeout boundary

The prior local closeout JSON had recorded `pending invitation cancelled`, but a fresh verification was attempted with two wrong runtime passwords and returned 401 before any local state change. That attempt overwrote the local receipt to `stage:start`; it is an environment/password selection problem, **not a demonstrated product defect** and not a verified fresh cancellation receipt. Root is handling local password selection and invitation readback separately. No further local login attempts are planned in this lane.
