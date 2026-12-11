# Active synthetic fiscal acceptance — 12 November 2026

The active release is **20261112-fiscal-synthetic-rc2**. At 12:36:38 Europe/Istanbul, all three served application asset sets uniquely matched the staged manifest, `/health` and `/health/ready` passed, and demo password mode remained enabled. The database was independently read as migration **96**, clean. No further restart or environment/key change is required for this release.

## Hosted evidence

- Ten existing demo accounts completed login, current-user read, tenant selection, permitted read and logout. The last account initially reached the shared IP login rate limit; after the wait it passed. This was not a password failure. Evidence: `tmp/bioindex-deployment/fiscal-rc2-demo-login-combined.json`.
- Administrative diagnostics reported PostgreSQL, local quarantine/secure storage and ClamAV UP. Fuat and Pınar have the intended separate maker/checker permissions; no grants, passwords or environment settings were changed during acceptance. Evidence: `fiscal-rc2-active-diagnostics.json`.
- Six fixed synthetic XML documents went through real hosted upload, completion and worker scanning to CLEAN. The signed specimen passed the pinned XSD and synthetic integrity/signer checks. Official rules remained UNAVAILABLE, revocation NOT_CHECKED and all six inbox records PARSED_UNVERIFIED with no invoice association.
- Fuat prepared/submitted the commercial response, self-approval was refused, Pınar approved, and the actual hosted worker persisted ACKNOWLEDGED. Independent database readback found exactly one adapter receipt and a COMPLETED work item.
- The four-source matching exercise completed with one correct unique match, one deliberate ambiguity, one unknown provider and one unmatched source. Four traces and the latest-run identity were persisted and read back. No real invoice association or payment was created.
- Checker signature read was allowed while verification was refused; matching catalog/cohort access was refused. Signature/approval/clock replay checks preserved their results. Advancing the newly owned, single-entry mailbox clock to its test due instant did not put its completed work item back into the overdue list or change the acknowledgement.

Main and supplemental receipts are `tmp/bioindex-deployment/hosted-fiscal-synthetic-acceptance.json` and `hosted-fiscal-synthetic-supplemental.json`. The first runner attempt encountered a relative upload URL it had not handled; it was corrected and resumed the exact owned document before any inbox creation. This required no application change and created no duplicate test document.

## Financial invariants and browser coverage

Read-only before/after database snapshots used explicit `app.tenant_id` and covered **20 billing/claim tables containing 146 existing rows**. Canonical content hashes were identical. Required allocation, settlement/recovery, payment and reimbursement tables were present. Independent readback confirmed six CLEAN documents, six unverified/unlinked inbox records, one response receipt, a completed response work item and four matching traces. Evidence: `tmp/bioindex-deployment/fiscal-rc2-independent-readback.json`. The preliminary snapshot without tenant context was discarded because row-level security hid the rows; it is not used as evidence.

Five actual Chromium browser journeys passed across administrator, member, clinical provider, provider billing and financial reviewer pages at desktop/mobile sizes, with 58 screenshots. No business writes or unexpected browser errors occurred. The unassigned electronic invoice number returned its expected `ELECTRONIC_NUMBER_NOT_FOUND` status at two viewport sizes. These five journeys prove reads and page behavior, not every role's business writes. Evidence: `tmp/full-acceptance-20261110/fiscal-active-ui-receipt.json`.

Two additional actual Chromium journeys passed for the new fiscal pages in about 31 seconds. Fuat viewed the completed matching group, signature evidence, acknowledged response and mailbox at 1440/390 pixels. Pınar viewed the acknowledgement with mutation controls absent and matching detail hidden. All observed maker business GETs succeeded; no business writes were attempted. The coordinator visually checked the mobile matching and desktop checker acknowledgement captures. Evidence and ten screenshots are under `tmp/full-acceptance-20261110/fiscal-active-new-ui/`; the test is `tests/e2e/hosted-fiscal-active-readonly.spec.ts`. An initial test-only route guard blocked the authentication tenant switch; allowing that authentication step fixed the harness, with no application edit or redeployment.

The total hosted browser gate for this activation is seven passed journeys (five existing core read journeys plus two new fiscal read journeys). Business writes are established separately by the actual hosted synthetic API/worker and independent database checks above. The active demo is ready for customer testing within this documented scope.

## Boundaries retained

This closes activation, the deployed local document/scanner path and the finite hosted synthetic fiscal journeys. Exact refusal of a fresh response at its deadline remains covered by native tests: the one tenantwide pinned commercial fixture was already acknowledged here, and no second tenant or altered fixture was manufactured merely to claim a second hosted journey. Alternative deployed S3/MinIO profiles, production fiscal trust/revocation, official rule completeness, real fiscal transport, institutional UAT and formal capacity remain distinct. Accounting, backup/restore and live MEDIGAP remain excluded.

The synthetic records are retained for review in the demo. They are identifiable examples, not customer fiscal documents or real payments. Previous core health, billing and accommodation acceptance retains the boundaries in the [completion register](../plan/project-completion-20261111.md).
