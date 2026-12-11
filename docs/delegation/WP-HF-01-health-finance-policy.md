# WP-HF-01: Health and finance policy resolution

**Local invoice-to-icmal plan complete (2026-10-14):** Astra’s L1–L9 are delivered: explicit named/tenant payer selection for invoice and icmal creation, DRAFT invoice payer correction, matching-payer membership, and operation-specific grant scope for all invoice/icmal reads, commands and stored-response replays. Independent reviews, 190 scoped frontend tests, authenticated native isolation proof, the full billing application package, eight workspace typechecks, both builds and pinned Go lint across 129 maintained packages pass. The final desktop/mobile rehearsal preserved existing demo records and rights. See the [local completion report](HF-01-local-completion-report.md), [checkpoint 22](../pilots/isbank-customer-demo.md#22-invoice-to-icmal-payer-continuity-and-local-plan-completion) and [presentation guide](../runbooks/customer-demo.md). HF-01 remains ACTIVE for the separately recorded institution mappings and production acceptance gates.

**Customer presentation phase complete (2026-10-14):** Flexible provider icmal creation and safe institution review are delivered with independent cross-review, **126/126 scoped tests**, workspace typechecks, both builds and scoped lint/format. Consolidated actual read-only desktop/mobile proof preserved the existing bank claim, financial records and rights with no business writes or page errors. Use [checkpoint 21](../pilots/isbank-customer-demo.md#21-consolidated-customer-rehearsal-completion) and the [presentation guide](../runbooks/customer-demo.md). Unnamed-payer creation is explicit; HF-01 remains ACTIVE for institution acceptance and production work.

**Current İş Bankası customer demo (2026-10-13):** DEMO_A now has an ACTIVE representative program/plan and published demo rights. The real browser/worker walkthrough reached an approved, invoice-ready claim for two nights / 2,000 TRY; Completed balance is 18 / 0 / 2 and Ready remains 20 / 0 / 0. See the [presentation guide](../runbooks/customer-demo.md). The earlier [binding checkpoint](../pilots/isbank-local-binding.md) preserves the preceding DRAFT state. HF-01 remains ACTIVE and institutional acceptance remains open; demo quantities/tariffs do not establish contractual bank values.

**Current demo follow-up (2026-10-14):** Checkpoints 14–16 cover member wallet/person-read scope, selected-claim billing preview and eligibility-to-case handoff; checkpoint 17 records the security proof and checkpoint 18 invoice preparation. Checkpoint 19 covers safe invoice-detail editing. Draft state is keyed by session/provider/invoice/source and captures the base ETag; external version conflicts retain edits and offer **Taslağı sil ve yeniden yükle** to discard them and load the current server draft. That action appears only during a conflict. For ordinary unsaved edits, return to the invoice list without saving to leave the detail. New candidates require fresh identity/provider/currency/earnings/readiness checks, while persisted allocations remain editable. A shared mutation lock, dirty/pending submit and cancel guards, exact amount-string and persisted-row preservation, and stale-callback/late-response guards protect the draft. The read-only browser proof used existing representative `DEMO-0001` (one persisted allocation), showed its own amounts and server difference, disabled submit with unsaved header/allocation edits, and cleared prior draft state after list navigation to a different REJECTED invoice. No writes occurred; existing invoices, the saved bank claim and entitlement balances remained unchanged. The existing invoice was not issued for the new bank claim. Same-route A→B is proved by mocks, not the real route chain. Desktop 1440 px/mobile 390 px checks found no overflow or page errors. The latest browser proof passed at 2026-10-14T05:34:00Z with no errors or writes; invoices, the bank claim and wallet balances were unchanged. Independent review passed 10/10 focused cases with no remaining material finding. The owner aggregate passed 49/49 tests across five provider files: M7 22, preparation flow 12, pure helper 4, billing claims 1, and detail lifecycle 10. Provider typecheck, lint and formatting passed, as did all eight workspace typechecks. This scoped result does not claim full CI success. Receipt: `tmp/customer-invoice-allocation/receipt.json`. See the [presentation guide](../runbooks/customer-demo.md) and [pilot dossier](../pilots/isbank-customer-demo.md). No new institutional rule, zero-difference policy, bank acceptance or complete MEDIGAP coverage is inferred.

**Checkpoint 20 (2026-10-14):** Provider batch membership draft/save/submit handling is implemented in the UI. Drafts are keyed by actor, tenant, grants, provider, batch and note tag, with set-based selections and a captured base ETag. New versions retain draft IDs; conflicts are explicit discard/reload, while clean refetches adopt the server state. Save and complete submit share a mutation lock; selection IDs are frozen during either operation and include off-page selections. Current context, provider, status, permissions and version are checked before every mutation, including password replay; late callbacks cannot mutate notices or cached state. Dirty membership disables submit and displays the save-first instruction. `BATCH_SIZE_OUT_OF_RANGE` gets server current/min/max guidance with a generic fallback for malformed details; configured server settings remain authoritative. The read-only proof changed one membership on existing draft `IC-202609-4BQ65NPQ`, showed the warning and enabled save, then reverted the selection. Its initial empty selection already had submit disabled, so the dirty nonempty submit transition is mock-tested. A separate decided batch was inspected on desktop 1440 px and mobile 390 px. The latest read-only browser proof passed at 2026-10-14T06:24:17.692Z with no errors or writes, and desktop/mobile screenshots were visually reviewed. Receipt: `tmp/customer-batch-composition/receipt.json`. No business writes occurred; existing invoice, batch, claim and wallet data stayed unchanged. No new bank claim, invoice or large invoice fixture was created. Password submit, version conflict, varied/malformed count details and permission-loss replay are mocked proof only. A delayed step-up A→B race was independently reproduced and fixed with batch-context keyed dialog state; B's dialog survives A's late auth response and can be cancelled to release the lock, with no stale A submission. No global auth-store change was made. Owner provider aggregate passed 59/59 across six files (M7 22, invoice preparation 12, helper 4, invoice detail 10, claims cancel 1, batch lifecycle 10); independent batch review passed 10/10; final M7+batch tests passed 32/32. Provider typecheck, all eight workspace typechecks, production provider build, lint and formatting passed. This scoped evidence does not claim full CI or alter institutional policy; client-side counts are not authoritative.

- Status: ACTIVE
- Date: 2026-10-13
- HF-01.1 contract detail is reviewed; HF-01.2 and HF-01.3a through HF-01.3i have bounded
  implementation evidence. HF-01.2b completes RETURNED-only invoice correction consistency;
  report: [HF-01.2b](HF-01.2b-report.md). HF-01.3g adds explicit grouped admission-window activation,
  exhaustive numeric parity and acknowledged tenant-calendar transition. Active tenants
  use published policy; inactive tenants retain the legacy UTC gate and 3f observation.
  Outcome parity remains unproven. Backend, UI, database, build and generator checks pass. The
  Oct 12 lint result was blocked by the export-format mismatch; Oct 13 maintained-package lint
  passes with zero issues across 129 packages. ADR-024 is Accepted as project architecture; live/institutional
  acceptance remains pending. HF-01.3h adds read-only batch submit/decision shadow comparisons;
  legacy gates remain authoritative. HF-01.3i adds explicit grouped batch count activation
  and active SubmitBatch runtime after exhaustive source/payer/date parity; threshold remains
  legacy/shadow-only. Focused and broad local checks pass; Oct 13 maintained-package lint also passes. See the
  [HF-01.3i report](HF-01.3i-report.md). HF-01.3j now has focused runtime, identity-backed
  authority/replay, UI and browser evidence for the remaining three finance consumers. HF-01.3k
  has focused typed period/carry-over/grouping, migration and runtime evidence; independent review
  passed after proof-link, preview-context and same-date cross-tenant command outcome checks. HF-01.3l
  adds a generic typed monthly count-exception capability with separate activation and protected
  proof; it does not bind a bank rule. Final local verification is complete: workspace typecheck
  (8 projects; workspace config explicitly skipped), all three workspace builds, maintained-package
  lint (129 packages, zero issues), scoped vet/gofmt, and 61-file generation with no drift all pass.
  Focused native monthly checks pass; the broad billing aggregate remains incomplete and is not
  claimed as passing. See the [3l report](HF-01.3l-report.md) for exact scope and historical failures.
  The initial affected-package cumulative command exited 1 only on 26 missing Turkish HTTP problem messages; all other package results passed, and targeted `httpx` passed after correction. The aggregate was not rerun. Oct 13 lint remediation is complete: maintained-package lint passes with zero issues across 129 packages; focused native guard tests pass and test-service cleanup is verified. See [lint remediation report](HF-01-lint-remediation-report.md). HF-01.4 functional evidence is complete for bounded scopes; owner/calendar and institutional acceptance remain pending.
- Related: [Master Plan section 5.1](../plan/KAPSORA_Master_Plan_v2.0.md#51-health-and-finance-policy-follow-up-2026-10-12), [Roadmap](../plan/ROADMAP.md), [accepted ADR-024](../adr/ADR-024.md), [ADR-006](../adr/ADR-006.md), [ADR-023](../adr/ADR-023.md), [İşBankası pilot dossier](../pilots/isbank-health-finance-pilot.md)

HF-01.3m adds immutable source annotations, advisory coverage, capability acknowledgements and legacy receipt compatibility. The synthetic regular-count pilot has local 49/50/100/101 command outcomes and final 7.618-second review of the mid-hash source reference bytes. The complete policy PostgreSQL package passes in 333.237s; targeted migration-from-empty passes in 5.297s; maintained-package lint passes across 129 packages with zero issues; eight workspace TypeScript projects and all three workspace builds pass (workspace config explicitly skipped; one informational large-chunk warning). Frontend seven-file/31-test and scoped checks pass. API application/domain/HTTP/httpx/cmd-api regression, scoped vet and diff check pass. The final mobile browser flow, including the text-wrapping CSS fix, passed with no external source requests. Screenshot review, scoped ESLint/Prettier, backoffice rebuild and cleanup passed. The earlier 900-second db/tests attempt had a stale expected value (67 vs 69) and timed out; the serial isolated retry passed in 907.628s (205 top-level tests, zero failures/skips, exit 0). The 61-file generator repeat passes without drift. The db/tests retry does not establish all-repository test success, production IAM certification, bank activation or institution acceptance is claimed. See [3m report](HF-01.3m-report.md).

**HF-01.3m closeout:** The bounded source-evidence implementation and synthetic pilot checks are complete, including final mobile visual review, corrected TS/TSX ESLint, Prettier, final backoffice build, scoped vet/gofmt, generator no-drift and cleanup. The earlier 900-second db/tests attempt had a stale expected value (67 vs 69) and timed out; the serial isolated retry passed in 907.628s (205 top-level tests, zero failures/skips, exit 0). No institution acceptance, production IAM certification, bank activation, deployment or commit is claimed. See [3m report](HF-01.3m-report.md).

**HF-01.3n checkpoint (2026-10-13):** Authenticated source-linked policy and consumer tests passed (policy 5.042s; three consumer cases 15.056s); the scoped six-package API aggregate passed 67 tests. Maintained lint (129 packages), scoped vet/gofmt, and the 61-file generated-hash comparison pass. The serial billing application aggregate passed 116 tests in 523.503s (zero failures/skips); final cleanup is complete (`tmp/hf013n-cleanup.log`). ADR-024 is Accepted as project architecture; HF-01 remains ACTIVE. IDs, dates and scopes are synthetic; numeric requirements follow the accepted PDF project baseline. No production IAM or institution acceptance is claimed. See [3n report](HF-01.3n-report.md).

**HF-01.3o closeout (2026-10-13):** Bounded payer-scoped inpatient admission implementation and independent review are complete. The first cumulative Go aggregate's two monthly-count privilege failures were corrected by narrowing migration 70 grants without weakening tests; that initial failure remains documented. Corrected policy PostgreSQL/cmd-api retry passed 79 tests; composed latest-per-package evidence totals 211 unique affected Go tests passing (not one aggregate rerun). Full `db/tests` passed 206 tests in 791.132s (zero failures/skips); final UI passed 25/25 serialized tests, lint/format/build, and browser visual review. Maintained Go lint (129 packages), scoped vet and 62-file generator comparison pass. Native PostgreSQL and Vite cleanup are verified. Details and evidence paths are in [3o report](HF-01.3o-report.md). HF-01 remains ACTIVE; ADR-024 is Accepted as project architecture. No live activation, bank acceptance, full MEDIGAP parity or outcome parity is claimed.


## 1. Purpose and boundary

Define and then implement a deterministic, tenant-scoped, effective-dated health and finance
policy contract, together with typed administration for supported fields. Preserve the existing
bounded PC-02 through PC-05 demo and technical acceptance scopes. This package does not claim
multi-institution policy acceptance.

The proposed resolution contract is in ADR-024: validated tenant/context; field precedence
contract > program > payer > tenant > documented application default; within one scope exact
service > category > all; reject ambiguous publication and return explicit legacy runtime
errors; half-open immutable effective versions; explicit business dates, provenance, and no
retroactive recalculation. Batch period eligibility may use a prior-period carry-over only
through an explicit configured exception. ADR-024 remains Proposed.

The detailed design admits only context actually supplied by the consumer: invoice/batch
headers use tenant and payer; admission windows start with their existing tenant binding.
Other scopes require explicit validated context. It distinguishes civil dates from timestamp
timezone conversion and keeps schedule and content revisions immutable.

## 2. Baseline evidence and observed boundaries

The following observations are the pre-change inspection on 2026-10-12. They are not
acceptance claims; the delivery checkpoint below records subsequent changes.

- **Existing capability:** CEL and versioned plan/contract foundations: [ADR-023](../adr/ADR-023.md), [ADR-006](../adr/ADR-006.md).
- **Policy enhancement:** health stay windows have defaults of 3 days back and 30 days ahead: [application](../../internal/health/application/inpatientstay.go), [domain](../../internal/health/domain/inpatientstay.go). Structured payer/program/contract/service applicability and effective-dated operational settings remain to be added where absent.
- **Existing capability:** billing batch invoice-count limits are configurable, with defaults of 1 to 500: [settings](../../internal/billing/settings/settings.go). These values are not universal institution requirements.
- **Management enhancement:** current tenant settings HTTP surface is lodging-only: [handler](../../internal/tenantsettings/transport/http/handler.go). Typed health/finance management is a separate scoped enhancement; do not expand historic [MGT-04](WP-MGT-04-typed-tenant-settings.md) implicitly.
- **Configuration behavior gap:** invalid health and billing settings currently fall back to defaults; define observable invalid-value handling under the proposed contract before changing behavior. Distinguish this from an absent setting with a documented default.
- **Consistency gap:** invoice dates are not currently checked against the batch period: [batch application](../../internal/billing/application/batch.go). Establish period and carry-over boundary semantics first.
- **Confirmed usability defect:** the invoice picker requests only the first 100 records without continuation: [queries](../../web/apps/provider/src/billing/queries.ts), [batch page](../../web/apps/provider/src/billing/BatchPage.tsx).
- **Semantic inconsistency:** [invoice domain](../../internal/billing/domain/invoice.go) allows superseding REJECTED; [batch review application](../../internal/billing/application/batchreview.go) closes claims as unpaid; [invoice UI](../../web/apps/provider/src/billing/InvoicePage.tsx) exposes correction only for RETURNED. Decide domain semantics before proposing claim reopening or a UI-only change.

## 3. Accepted project baseline and external references

The user-provided local `MEDIGAP_ST_KK.pdf` is the 47-page Is Bankasi health facility guide,
version 1.9. Its file creation metadata is dated 2020-05-12; that is not a verified current
policy publication date. The source remains local and is not copied into this repository.
On 2026-10-13 the user accepted the PDF as the current project/pilot rule baseline, with
future changes and additions managed through versions. Its age is not a project approval
blocker. The entitlement-query example on page 5 and inpatient-entry rule on page 9 concern
different operations. The inpatient 10-day backdate/no-future rule and regular 50-100 invoice
count rule on page 19 are accepted baseline requirements; the conditional following-month
exception now has a generic typed local capability, while its bank-specific population, timing,
and waiver definitions remain unresolved. These are not
application defaults or evidence of external institutional acceptance. See the
[pilot dossier](../pilots/isbank-health-finance-pilot.md) and
[evolving-rule continuation plan](HF-01-evolving-rules-plan.md).
The [47-page catalogue](../pilots/isbank-rule-catalogue.md) and
[public-source audit](../pilots/medigap-public-source-audit.md) extend the original source
review. Subsequent clarification answers are tentative source-checkable interpretations;
the user explicitly warned they may be incomplete or mistaken. See the
[3l typed exception design](HF-01.3l-implementation-design.md) for the neutral local capability.

Reviewed on 2026-10-12: [Is Bankasi Medigap facility
flow](https://medigap.isbank.com.tr/Facility.htm) and [VakifBank Medigap facility
flow](https://saglik.vakifbank.com.tr/medigap/Facility.htm). Their published material supports a
shared flow; the latest published revision located was 2023. This does not verify production
behavior.

**Policy enhancement:** outpatient/inpatient batch grouping is absent from the current
HEALTH-level grouping. Add supported grouping dimensions only as applicable configured
rules, not universal separation. **Workflow mapping to assess:** the current intra-stay
extension differs from the accepted guide's close/open example (pages 9-12). The full-source
catalogue must distinguish a user-interface example from a required domain transition and
record the consumer and acceptance cases before changing the workflow. Selected HF-01 field
delivery does not establish full MEDIGAP workflow coverage.

## 4. Work sequence

1. **HF-01.1 - Contract design.** Resolve precedence, date inputs and timezone normalization,
   period boundaries/carry-over, missing/invalid/ambiguous behavior, migration provenance, and
   rejection/correction domain semantics. Keep open decisions visible in ADR-024.
2. **HF-01.2 - Bounded consistency fixes.** Address independently verified defects where
   contract decisions are not dependencies: picker pagination first; period checks and
   invalid-value handling after their contracts are resolved; invoice correction only after
   the terminal/correctable semantics agree. Independent work need not wait on unrelated
   institution-specific questions. Preserve completed PC acceptance evidence as regressions.
3. **HF-01.3a - Pure resolver foundation.** The typed registry, pure schedule resolution,
   preview, and read-only legacy inventory are implemented; see the
   [design](HF-01.3-implementation-design.md) and [report](HF-01.3a-report.md).
   **HF-01.3b - Internal persistence and publication.** Implemented under the scoped
   [design](HF-01.3b-implementation-design.md); focused tests pass, see the
   [report](HF-01.3b-report.md). **HF-01.3c - HTTP and typed administration UI.** Implemented
   within the [approved design](HF-01.3c-implementation-design.md); focused Go/API, identity,
   synthetic browser-flow, focused UI safety tests, workspace typecheck, and scoped
   ESLint/Prettier evidence pass. Go lint is toolchain-blocked as recorded in
   the [report](HF-01.3c-report.md). **HF-01.3d - Invoice submission shadow integration.**
   Implemented and verified under the [design](HF-01.3d-implementation-design.md), recording
   comparisons for tolerance and image requirements while legacy gates remain authoritative;
   see the [report](HF-01.3d-report.md). **HF-01.3e - Explicit invoice activation and runtime authority.**
   Migration 63 adds parity-gated field activation, operator endpoints/UI, and policy-authoritative
   invoice submission for the two observed fields; see the [design](HF-01.3e-implementation-design.md)
   and [report](HF-01.3e-report.md). Live activation and other consumers remain separately gated.
4. **HF-01.4 - Acceptance.** Record focused backend/UI checks and real-role evidence. Owner
   and calendar gates remain separately owned.

| Slice | Status |
| --- | --- |
| HF-01.1 contract detail | Detailed and independently reviewed; ADR-024 remains Proposed |
| HF-01.2 invoice picker | Implemented; 15/15 billing UI tests and scoped checks pass |
| RETURNED-only invoice correction consistency | Implemented and focused-verified; see [HF-01.2b report](HF-01.2b-report.md) |
| Period validation and invalid settings | Contract described; coordinated implementation and acceptance remain pending |
| HF-01.3a typed resolver and read-only legacy foundation | Implemented; domain, application, PostgreSQL, regression and static evidence recorded in [report](HF-01.3a-report.md); lint toolchain gate pending |
| HF-01.3b internal persistence, authority and publication | Implemented; focused policy, identity, migration and tenant-settings tests pass; lint toolchain-blocked; see [design](HF-01.3b-implementation-design.md) and [report](HF-01.3b-report.md) |
| HF-01.3c typed administration HTTP and UI | Implemented; focused backend/API, identity, UI safety and synthetic browser flow pass; Go lint toolchain-blocked; see [design](HF-01.3c-implementation-design.md) and [report](HF-01.3c-report.md) |
| HF-01.3d invoice submission shadow integration | Implemented; 8 observation and 75 billing tests pass, vet/format/sqlc checks pass; lint toolchain-blocked; see [report](HF-01.3d-report.md) |
| HF-01.3e invoice activation and policy-authoritative runtime | Implemented and locally verified; broad billing/policy/API suite, final runtime/reviewer focused tests, frontend tests/typecheck/build, generators and OpenAPI checks pass; Go lint toolchain-blocked; see [design](HF-01.3e-implementation-design.md) and [report](HF-01.3e-report.md) |
| HF-01.3f health admission shadow observation | Implemented; targeted health, policy, billing and settings tests pass; initial broad run interrupted by confirmed host suspension; serial health application and HTTP rerun passed; lint toolchain-blocked; see [design](HF-01.3f-implementation-design.md) and [report](HF-01.3f-report.md) |
| HF-01.3g grouped health admission activation and runtime | Implemented and locally verified; explicit date-transition acknowledgement, exhaustive numeric parity, exact-zone binding, API/UI and runtime tests pass; outcome parity unproven; Go lint toolchain-blocked; see [report](HF-01.3g-report.md) |
| HF-01.3h batch submit and decision shadow observation | Implemented and locally verified; legacy gates remain authoritative; focused and broad billing/policy/API suites, independent review, scoped vet and repeat sqlc drift checks pass; Go lint is toolchain-blocked; see [report](HF-01.3h-report.md) |
| HF-01.3j remaining finance consumers | Implemented; focused consumer/review/UI evidence and all billing/claim/health/policy/API/database package results pass except initial HTTP catalog failure; targeted `httpx` rerun passes after repair (aggregate not rerun); Oct 12 lint status was toolchain-blocked; Oct 13 maintained-package lint passes with zero issues across 129 packages; see [report](HF-01.3j-report.md) and [remediation report](HF-01-lint-remediation-report.md) |
| HF-01.3k typed period, carry-over and health grouping | Implemented with focused policy, migration 67, billing runtime, same-command/same-date two-tenant `SubmitBatch` outcome test, independent review, final selected frontend 47/47 tests, workspace typecheck, changed-file ESLint/Prettier and backoffice/provider builds; all other cumulative package results pass; targeted `httpx` rerun passes after catalog repair (aggregate not rerun); Oct 12 lint status was toolchain-blocked; Oct 13 maintained-package lint passes with zero issues across 129 packages; see [report](HF-01.3k-report.md) and [remediation report](HF-01-lint-remediation-report.md) |
| HF-01.3l typed monthly count exception | Generic schema-2 capability, tenant-scoped aggregate/proof, separate activation, and HEALTH first-submit classification capture implemented. Five narrowly scoped native PostgreSQL reviewer groups and four monthly billing fixtures pass. Final frontend aggregate passed 10 files/52 tests; three focused mock service worker (MSW) pair-parity client tests passed, as did the final six-stage mock browser flow. Workspace typecheck, all three workspace builds, maintained-package lint, scoped vet/gofmt, 61-file generator drift, Spectral and non-breaking OpenAPI diff checks pass. Policy PostgreSQL passed in 392.525s. Initial billing aggregate timed out during ordinary reimbursement-read fixture migration. A later billing-only run exited 1 after 694.452s with one stale fixture failure in `TestMonthlyCountReviewActualSourceRowsAt49And50`, missing the new writer acknowledgement; its binary predated the fixture correction, and other billing tests passed per owner evidence. The corrected fixture and focused native `TestMonthlyCount*` reviewer cases pass. Final post-lint native command `go test -p 2 -timeout 600s ./internal/healthfinancepolicy/infrastructure/postgres ./internal/billing/application -run '^(TestMonthly|TestMonthlyCount)' -count=1` passed (40.236s policy, 29.731s billing); owned PostgreSQL/Vite services and the timed-out fixture database were cleaned up. The broad billing aggregate remains incomplete; no full-suite pass is claimed. A separate six-package Go aggregate exited 1 only on missing problem-message entries; focused HTTP catalog test passes; aggregate not rerun. No bank-specific config or activation; see [report](HF-01.3l-report.md) |
| Live activation, deployment, institutional acceptance and other consumers | Pending; no production activation or deployment |
| HF-01.4 local evidence matrix | Bounded functional evidence and Oct 13 maintained-package lint closure COMPLETE (129 maintained packages, zero issues); focused native tests and cleanup pass. ADR-024 is accepted as project architecture; actual tenant calendar transition, live institution and operational acceptance remain pending; see [matrix](HF-01.4-local-evidence.md) and [lint remediation report](HF-01-lint-remediation-report.md) |

## 5. Acceptance evidence required (overall policy acceptance UNVERIFIED)

- Two synthetic institutions resolve different rules for the same service/date; same-tenant
  contexts are explicit and cross-tenant reads/writes are denied. Expected outcomes differ
  without a code deployment or configuration leakage.
- Effective-boundary changes select the expected version; prior decisions retain version
  and input provenance without retrospective recalculation.
- Missing/defaulted, invalid, and ambiguous values are distinguishable; invalid applicable
  values do not silently fall through.
- Invoice dates obey batch-period eligibility, configured grouping/cap, and any explicit
  prior-period exception. Eligible invoices beyond the first 100 remain selectable;
  page failures and retries retain selections, while scope changes invalidate stale choices.
- Return/reject correction semantics agree across API, domain, UI, and claim ledger. No
  claim reopen behavior is assumed before the domain contract is decided.
- Allowed and denied administrators, publication audit, stale updates, retries, replay,
  conflicts, and concurrency preserve existing approval/separation and tenant invariants.
  There are no duplicate authorizations, reservations, consumption, invoices or settlements.
- Migration preserves results for valid existing configuration, reports invalid values, and
  retains truthful legacy provenance rather than inventing policy versions for old decisions.
- Focused backend/UI evidence and real-role evidence are recorded. Owner and calendar
  acceptance remain separate.

## 6. Exclusions

Direct external connectors; generic workflow rewrite; production configuration edits; rewriting
historical ledger/data; universal inpatient-extension or rejection semantics; changing PC-02
through PC-05 completed bounded scope.

## 7. Reporting

Use the [work-package report template](REPORT_TEMPLATE.md). Update this package and ADR-024 with
evidence and decisions; do not mark proposed architecture accepted merely because an
implementation exists.

## 8. Delivery checkpoint (2026-10-12)

HF-01.1 now defines typed fields and compatibility bounds, admitted context, category-path
specificity, civil dates versus timestamps, inclusive batch periods, immutable schedule
revisions, migration parity and invalid-value cutover. Independent review corrected two
multi-stage uses: batch thresholds resolve at submission and decision, while reimbursement
duplicate windows resolve at creation and submission. Each command retains its own version.
Invoice correction is proposed only for RETURNED; final REJECTED remains terminal, with
existing undecided-review reversal kept separate. No financial transition code was changed.

HF-01.2 keeps the invoice-picker API unchanged. `InvoiceSummary` exposes payer and currency
but not domain; client filtering can match payer/currency, while the server still validates
domain at save. Exposing domain in the candidate API is a separately recorded follow-up;
do not fabricate a missing field or claim full candidate eligibility filtering.

The [picker](../../web/apps/provider/src/billing/BatchPage.tsx) now requests cursor pages
through a [dedicated query](../../web/apps/provider/src/billing/queries.ts), scoped to the
editable draft's provider. A page size of 100 is a transport bound, not an icmal-count rule.
Loaded rows and selected invoices survive later-page failures and retries; duplicate rows
render once. Existing batch members remain selected. Tenant/provider/batch/ETag changes
invalidate stale unsaved choices. A filtered page with more results does not claim that the
whole candidate set is empty. The backend still owns final membership validation.

Validation on 2026-10-12:

- `pnpm exec vitest run --project provider web/apps/provider/src/m7.test.tsx`: **15/15 pass**.
  New cases cover saving a second-page invoice beyond the first 100 alongside existing
  members, excluding a different payer, later-page failure/retry with selection and dedupe,
  and unsaved-choice reset after ETag refresh.
- `pnpm --filter @kapsora/provider typecheck`: pass.
- Scoped ESLint and Prettier for `billing/BatchPage.tsx`, `billing/queries.ts` and
  `m7.test.tsx`: pass; `git diff --check`: pass.
- Independent source review identified the API summary's missing domain field; no API,
  schema, live configuration, financial transition, or real provider mutation was added.

These are local component/mock-backed regressions and static checks, not real-bank or
live-role acceptance. HF-01.3 resolver/administration and overall HF-01.4 remain pending.

HF-01.3a delivers the typed nine-field registry, pure resolution and full schedule validation,
application preview, read-only legacy inventory and shadow report, and caller-tenant-transaction
PostgreSQL adapter. See the [design](HF-01.3-implementation-design.md) and [delivery report](HF-01.3a-report.md).
Domain/application tests, isolated PostgreSQL adapter tests, existing billing/health/tenant-settings
regressions, vet, formatting/import checks, and diff check pass. `golangci-lint` remains blocked by
an analyzer/toolchain export-format incompatibility. No schema, routes, grants, UI, persisted
publication, runtime consumer wiring, or cutover is included. ADR-024 remains Proposed; HF-01.4
and broader policy acceptance remain pending.

At the HF-01.3b checkpoint, that slice implemented migration 62, immutable typed content and complete proposals, publication
with an atomic tenant head, current identity-backed authority, idempotent command receipts,
audit, and authenticated reads. Existing health and billing consumers remain unchanged. The
implementation and four new migration-constraint SQL tests pass against an isolated PostgreSQL
18.4 cluster; lint is toolchain-blocked. The temporary test cluster is stopped. See the
[design](HF-01.3b-implementation-design.md) and [delivery report](HF-01.3b-report.md). No role
grants, routes, UI, deployment, operator DB migration, or runtime cutover are included. ADR-024
remained Proposed; HF-01.3c implementation and HF-01.4 acceptance were still pending at that
checkpoint.

HF-01.3c delivers 11 typed administration operations, the generated contract/client, current
identity-backed capabilities, and stored-schedule backoffice preview/management. Focused policy,
HTTP, cmd/api, identity application, vet, Spectral and OpenAPI compatibility checks pass. Full
synthetic Playwright author-to-separate-publisher flow, focused UI safety tests, workspace
typecheck, scoped ESLint/Prettier and visually inspected desktop/mobile screenshots pass. Go lint
is blocked by the analyzer's export-format v4 ceiling. No migration, grants, live database
changes, deployment or consumer cutover were added. ADR-024 remains Proposed; HF-01.4 and
broader policy acceptance remain pending. See the
[3c report](HF-01.3c-report.md).

**HF-01.3d implemented and focused-verified (2026-10-12):** Real invoice.submit records
shadow comparisons for billing.allocation_tolerance and billing.invoice_requires_image in
the existing append-only audit. Legacy runtime values remain the only gate inputs. Eight focused native PostgreSQL observation tests and all 75 billing application tests pass
on the final source; vet, formatting, sqlc no-drift and independent review pass. The wider
aggregate command reached its 300-second timeout during a fixture-migration test, then the
billing suite passed separately with a 600-second timeout. golangci-lint is blocked by the Go
export-data version mismatch. No activation, migration, UI, endpoint, permission, grant,
deployment, or institutional value is included. ADR-024 remains Proposed; see the [report](HF-01.3d-report.md).

**HF-01.3e implementation checkpoint (2026-10-12):** Migration 63 adds explicit append-only
activation for `billing.allocation_tolerance` and `billing.invoice_requires_image`, gated by
exhaustive parity with the complete legacy source. Production invoice submission now captures
activation, policy head and legacy source in one SQL snapshot and applies active values to the
real gates with immutable per-field provenance. Broad billing/policy/API, frontend typecheck,
focused tests/build, generator and OpenAPI checks pass; additional final runtime and independent
review tests pass. Go lint remains toolchain-blocked. No live activation, deployment, grants, or institution
acceptance occurred; ADR-024 remains Proposed. See the [3e report](HF-01.3e-report.md).


**HF-01.3f implementation checkpoint (2026-10-12):** `CreateStay` now records a read-only
comparison of the unchanged UTC legacy admission outcome and proposed tenant-local policy
outcomes in its existing successful audit. The observation uses tenant-only health keys, one
captured head/zone/observed-settings snapshot, safe redaction and savepoint-contained shadow
failures. Targeted health admission tests (41.285s), health-policy application/PostgreSQL tests,
billing/settings tests, scoped vet, sqlc generation/hash check and independent core review are
confirmed. The initial broad run timed out during a fixture migration after confirmed Windows
Modern Standby (46m57s); serial health application and HTTP reruns passed (191.861s and
159.806s), completing scoped regression verification. Scoped `golangci-lint` exits 1 because the analyzer
supports Go export format v4 but the compiler provides v5; zero printed issues are not a pass.
No health activation, migration, API/UI change, grant, deployment or live DB change occurred.
ADR-024 remains Proposed; health date-compatibility activation and HF-01.4 acceptance remain
pending. See the [3f report](HF-01.3f-report.md).

**HF-01.3g implementation checkpoint (2026-10-12):** Grouped activation for the two tenant-only
inpatient window fields now requires exhaustive numeric parity and the explicit
`utc_to_tenant_calendar_day_v1` transition acknowledgement. Outcome parity is expressly not
proven. Migration 64 is append-only with forced tenant RLS; active runtime uses the captured
activation and immutable schedule, while inactive behavior retains the UTC legacy gate and 3f
shadow. Exact zone binding is permanent and mismatch fails closed; no rebind/deactivate path is
provided. Confirmed Go, focused PostgreSQL, typecheck, UI, vet, OpenAPI compatibility, mock-browser
and independent-review evidence is detailed in the [3g report](HF-01.3g-report.md). Billing application regression, production build, frontend lint/format and repeat generator drift
checks passed; the filtered settings command matched no tests. Go lint was attempted but blocked by
the Go export-format incompatibility. Standalone billing settings tests passed (0.381s); diff check and gofmt passed. The isolated
PostgreSQL cluster was cleanly stopped with zero test databases/connections, and mock Vite was stopped. No live activation, deployment or
institution acceptance occurred. ADR-024 remains Proposed; HF-01 remains ACTIVE and HF-01.4
acceptance, zone-transition governance and institutional acceptance remain pending.

**HF-01.3h implementation checkpoint (2026-10-12):** `SubmitBatch` observes the count pair at
the stored period's civil date and the threshold at submit-local date; `DecideBatch` observes
only its threshold at its own command-local date. The existing legacy values and gates remain
authoritative. One SQL snapshot captures zone, policy head, validated payer and all seven billing
settings keys; actual legacy scalars remain memory-only and snapshot versions are observed
metadata, not provenance for the earlier gate. Recoverable shadow failures use a savepoint;
transaction-control failures and cancellation propagate. Focused policy/adapter, predicate,
captured-head/publication, first-hook, no-head, denied-step-up, API wiring and independent-review
evidence passed. Repeat sqlc generation had zero drift across 51 generated Go files; scoped vet
and the broad policy/API and billing suites passed. Lint remains blocked by the Go export-format
mismatch. The isolated PostgreSQL test instance was stopped cleanly; see the [3h report](HF-01.3h-report.md). No
activation, API/UI, migration, grants, operator database work, deployment or institution
acceptance occurred. HF-01 remains ACTIVE, ADR-024 Proposed and HF-01.4 pending.


**HF-01.3i implementation checkpoint (2026-10-12):** Migration 65 and explicit one-way
activation make the batch minimum/maximum pair authoritative together at real submission only
after exhaustive legacy source, payer and date parity. Count policy uses the stored period
start's civil date; active submission ignores retired count rows while preserving the other
five legacy setting semantics. Decision threshold remains legacy-authoritative and shadow-only,
with mixed audit namespaces kept explicit. Focused proof/control/PostgreSQL/HTTP/migration tests,
10 UI/mock tests, API-client/backoffice typecheck and ESLint, scoped vet, 55-file generator
no-drift and final synthetic desktop/mobile browser flow pass. Independent Sol review found no
defect; real `SubmitBatch` policy publication/activation boundary and effect checks also pass.
Final build, OpenAPI checks, workspace typecheck and scoped ESLint pass. UI evidence is
26 tests across runs (25 in the six-file run, then the two safety-file tests on a serial rerun;
not a single combined run). Broad policy/API and billing suites pass.
Go lint is toolchain-blocked by export format v5/v4. No live activation, deployment, operator DB
work, grants or commit occurred. HF-01 remains ACTIVE and ADR-024 Proposed. See the
[3i report](HF-01.3i-report.md).

**HF-01.3j implementation checkpoint (2026-10-12):** The remaining batch decision threshold,
settlement checker threshold and reimbursement duplicate window now have focused activation and
runtime evidence. Independent Sol review passed: actual batch submit/decision and reimbursement
create/submit tests select distinct revisions; identity-backed replay, expiry, revoked-read and
atomic audit-failure checks pass. The three-field admin browser flow and responsive views pass,
including the fingerprint canonicalization regression. Original aggregate package results and
HTTP catalog repair are recorded in the [3j report](HF-01.3j-report.md); the aggregate was not rerun.

**HF-01.3k implementation checkpoint (2026-10-12):** The separately activated typed batch period,
bounded carry-over and optional health case-type grouping are implemented. Focused policy/core,
migration 67, real billing runtime, locking and 27 UI tests pass. Independent review identified a
publication/schedule/rule proof cross-link; composite foreign keys, an exception/rule trigger and
hypothetical preview context validation were added, with focused reviewer reproduction passing,
including app-role direct-SQL constraint and restricted-source-read checks. The same-date
two-tenant `SubmitBatch` regression also passes: the minimum-1 tenant submits with policy
provenance; the minimum-2 tenant is denied with the batch left DRAFT and no invoice/audit/outbox/
work-item effects. Independent review is complete; all other cumulative package results passed and targeted `httpx` passed after the catalog repair. The aggregate was not rerun.
No parity with a former period/grouping gate is claimed.
See the [3k report](HF-01.3k-report.md).

HF-01 remains ACTIVE and ADR-024 Proposed. No live activation, grants, deployment, operator DB
change, commit or institution acceptance occurred.

**HF-01.2b implementation checkpoint (2026-10-12):** Invoice correction is now RETURNED-only
across domain, guarded SQL, OpenAPI/error copy and mock submission. Focused PostgreSQL tests,
independent rollback/boundary review, mock/provider tests, typechecks, scoped frontend lint/format,
provider build, scoped Go vet and OpenAPI checks pass. The broad billing/API suite and final focused correction tests pass on final source; root
completed repeat generator drift checks across 52 files with zero SHA256 drift after final
contract regeneration; see the
[report](HF-01.2b-report.md) for the completed evidence and Go lint toolchain blocker.
Final REJECTED remains terminal; the existing undecided-review reversal, historical chains and
exact replays remain unchanged. No migration, live DB change, activation, deployment or
institution acceptance occurred. Period/carry-over, batch settings and remaining consumers,
HF-01.4 and institutional acceptance remain pending.

**2026-10-13 lint-remediation checkpoint:** The Go export v5/v4 mismatch was addressed with golangci-lint 2.14.0 and workspace-toolchain-aware cache/install helpers. PowerShell and Git Bash helper verification and uncapped HF-scoped lint pass; maintained-package lint passes with zero issues across 129 packages, and focused native int32-guard tests pass. Test-service cleanup is verified. See [lint remediation report](HF-01-lint-remediation-report.md). HF-01 remains ACTIVE; ADR-024 Proposed; institutional acceptance remains unverified.

**HF-01.3l implementation checkpoint (2026-10-13):** A generic explicitly configured monthly invoice-count exception is implemented with schema-2 content, server-side tenant-scoped aggregation and proof, and separate one-way activation. The first successful HEALTH invoice submission captures exact classification/lineage; known and UNKNOWN outcomes remain immutable through later return/correction. Uncaptured legacy returned/cancelled invoices are unsupported for grouped mode; `NONE` grouping still counts configured statuses. The Isbank source catalogue covers all 47 PDF pages and records 52 atomic entries; public source audit has 69 HTML responses (68 HTTP 200, one advertised VakifBank guide 404), 32 byte-identical paired static Facility pages, and one sampled UAT video. Five narrowly scoped native PostgreSQL reviewer groups, four monthly billing fixtures, and corrected focused native `TestMonthlyCount*` cases pass. The policy PostgreSQL package passed in 392.525s. The final frontend aggregate passed 10 files/52 tests, three focused post-MSW pair-parity client tests passed, and the final six-stage browser flow passed. Workspace typecheck, all three workspace builds, maintained-package lint, scoped vet/gofmt, 61-file generator drift, Spectral and non-breaking OpenAPI diff checks pass. The initial billing aggregate timed out during ordinary reimbursement-read fixture migration. A later billing-only run exited 1 after 694.452s on exactly one stale fixture in `TestMonthlyCountReviewActualSourceRowsAt49And50`, missing the newly required writer acknowledgement; the binary predated the fixture correction, and other billing tests passed per owner evidence. The corrected fixture and focused reviewer cases pass. The final post-lint native monthly guard/proof command passed, and owned PostgreSQL/Vite services plus the timed-out fixture database were cleaned up. The broad billing aggregate remains incomplete and is not described as passing. A separate six-package Go aggregate exited 1 only on missing problem-message entries; focused HTTP catalog repair passes, aggregate not rerun. No bank-specific schedule, live activation, deployment or institutional acceptance is claimed. See [3l report](HF-01.3l-report.md), [pilot dossier](../pilots/isbank-health-finance-pilot.md), [rule catalogue](../pilots/isbank-rule-catalogue.md) and [public-source audit](../pilots/medigap-public-source-audit.md).
