# Customer demo usability — three-hour execution plan

Planning owner: **gpt-6-astra**. Execution window: **2026-11-09 18:11:30–21:11:30 UTC**, corresponding to **21:11:30 Istanbul on 9 November–00:11:30 Istanbul on 10 November**. This is a bounded autonomous work session, with root integration and acceptance throughout, and one consolidated release candidate near the end. It is not permission to modify demo business records or activate an external deployment.

## Outcome and constraints

A first-time customer should understand their current workspace, locate the relevant record, understand its status and available next action, and recover from a failed read without losing their place. Health orchestration remains the primary journey; lodging is supporting functionality. Improve observable workflow defects before cosmetic changes. Preserve flexible institutional rules, server decisions, financial decimal strings, role projections, tenant isolation, and existing demo data.

The workspace already contains extensive uncommitted work. Preserve it, use tightly scoped edits, and never reset, clean, stash, or overwrite another stream's files. Do not read credentials or secret files. No migrations, seed/reset, payment/claim/report decisions, live writes, native-service changes, or panel restart. The user is away and panel access is unavailable. A tested/staged package is not an activated deployment.

## Starting evidence

Recent work reported by the root integrator before this session:

- Shared shell, login and action-focused tour; home and batch review; backoffice worklist and request review; provider request list and detail are complete in the preceding iterations.
- Provider earnings now makes selected claims and their own approved amounts clear; invoice listing has URL pagination.
- Latest staged package is `20261109-billing-guidance-rc1`; active workspace release is `workspace-redesign-rc2`. These are separate states. This plan does not independently certify those packages.

Sources inspected for this plan: `PRODUCT.md`, `DESIGN.md`, `docs/runbooks/customer-demo.md`, `docs/plan/ROADMAP.md`, provider claims/cases query and page implementations, member home/reimbursement implementations, provider/member help route maps and tour content. Historical October test receipts in those documents are historical evidence, not tests of November changes.

Concrete remaining observations from source:

1. Provider `claims/ClaimListPage.tsx` renders only `query.data.items`. `useClaims` requests one list page, the page has no continuation control or retry, and a refresh error replaces the loaded list. This can hide older work and interrupt the billing desk. Confirm the API cursor contract before implementing continuation.
2. Member `reimbursement/ReimbursementsPage.tsx` also renders one page with no continuation or retry. `billing.myReimbursements` currently requests `limit: 50` and exposes only a status argument. Any continuation change must verify the existing endpoint supports cursor input; do not add a backend feature just to fit this iteration.
3. That member list displays approved amount when present, otherwise requested amount, without labeling which amount the row shows. A member cannot reliably interpret the number across statuses.
4. `ReimbursementPage.tsx` computes scan as null during absent/pending/failed document reads, while the submit button is disabled only for a non-null, non-clean scan. Verify the intended document requirement and existing tests: if a clean receipt is required, this is a higher-priority command-availability defect than layout. Keep server validation intact; repair UI read gating and explain loading/error/retry.
5. Provider case detail is already divided into encounters, documents, reports, stays and claims with significant read/draft safety protections. Its page header does not orient a new operator to these chapters. The case claim panel reads at most 50 records and labels its open count from that subset. Case list has continuation/retry already, but its filter is local state. Audit completeness and navigation before adding visual summary cards.
6. Member home is already structured around balances, booking completeness and reimbursements. Avoid redoing it. Help route maps already cover major provider/member pages; additional help must explain a verified missing step, not duplicate existing coverage.
7. Root's reviewer independently reported an earnings date-boundary defect: `EarningsPage` mixes a UTC ISO-derived today with a local month start. In positive time zones at the beginning of a month, this can produce `from > to` and omit the current local day. Prioritize a small consistent browser-local calendar helper and rollover regression tests. Do not hardcode Istanbul or change server accounting/time-zone policy.

## Execution and ownership

Use at most **two parallel `gpt-6-sol` implementation/review streams**, plus root integration/acceptance. Difficult reasoning, implementation and complex review use Sol explicitly. Bounded routine verification or documentation may use **`gpt-6-luna`** only where independent work is useful. Replanning and decomposition remain Astra. Do not spawn agents to fill capacity. Reuse completed streams when practical.

Root owns the acceptance ledger, shared locale integration when conflicts arise, validation commands, consolidated build/package and final report. Agents own separate page/query/test paths. Shared `tr.json`/`en.json` and API-client edits must be coordinated before writing; either reserve disjoint key sections with root approval or return exact additions to root. A review stream must inspect the final source it reports on, rather than relying on the implementer's summary.

### Iteration 1 — restore complete, understandable work lists (18:11:30–18:55 UTC)

**Sol A: provider claims desk.** Own provider `claims/ClaimListPage.tsx`, the relevant list hook in `claims/queries.ts`, and focused tests. Verify list API contract, expose existing continuation, retain known rows on later-page/refetch failures, give retry and clear loaded-result wording, and distinguish filtered empty from no claims. Preserve status filtering, existing permissions, stable record links and exact amount/projection behavior. Do not modify financial commands or claim detail unless a narrowly proved blocker requires root reassignment.

**Sol B: member reimbursements.** Own member reimbursement list/detail/query files and focused tests. First investigate the scan/read gating finding and fix it if confirmed. Add labels distinguishing requested and approved amounts, useful status/next-step copy, read-error retry, and continuation only through existing supported API behavior. For partial lists without a supported cursor, state the limit honestly rather than claim all history. Keep mobile layout and keyboard usability coherent; do not redesign upload, entitlement evaluation or bank-account handling.

**Root acceptance:** inspect API contracts and stream boundaries; run targeted tests on integrated files; check TR/EN key consistency and permissions; review actual rendered screens where a local safe preview is available. Preserve all demo records. Route any higher-severity reproduced finding ahead of planned polish.

**Immediate bounded correction:** assign the confirmed earnings date-boundary fix to an available routine-edit Luna stream or root while Sol scopes remain disjoint. Cover positive-offset month rollover and ordinary local dates, and verify the resulting inclusive calendar bounds. This defect takes priority over optional presentation changes.

### Iteration 2 — clinical journey orientation and independent scrutiny (18:55–19:40 UTC)

**Sol A: clinical case navigation, only after list work is accepted.** Audit `health/CaseListPage.tsx`, `CasePage.tsx` and relevant stay/report entry links. Prioritize a demonstrated inability to find older records, misleading subset counts or lost filter/navigation context. Add bounded chapter orientation or accessible in-page links if it materially shortens locating reports/stays/claims. Show only permitted chapters; counts must be explicitly loaded-record counts unless completeness is established. Do not infer a clinical sequence or create new clinical recommendations. Existing admission, report, diagnosis and financial-projection guards stay intact.

**Sol B: independent review of iteration 1 and member continuation.** Inspect pending/error/retry, stale refresh, empty data, second-page failures, duplicate boundary rows, filter switching and route changes. For command gating changes, inspect whether late reads/results can affect a different reimbursement. Implement only agreed fixes in its owned scope. If no material finding remains, examine one member desktop/mobile journey for unclear status/action presentation; do not broaden into a new member health product.

**Root acceptance:** retain the existing case/stay/report safety suites, verify clinical-only versus financial-only projections, and confirm no unauthorized data calls or newly visible commands. Stop clinical enhancement at a coherent tested boundary.

### Iteration 3 — contextual help and cross-journey finishing (19:40–20:20 UTC)

Choose work from evidence gathered in the first two iterations rather than filling all categories:

- One Sol stream repairs remaining concrete review findings or a broken customer-demo route.
- The other Sol stream checks help/tour wording against changed screens: what is saved, submitted, under review, approved, invoice-ready or paid; what to do when a read fails; how to return to the list. Update only inaccurate or missing guidance. Existing tours can direct real writes, so they must not imply a read-only demonstration when a button creates/submits a record. Do not automate demo business actions.
- If both streams are clean, use the time for independent end-to-end read-only acceptance and accessibility review, not arbitrary styling. Root coordinates locale/test ownership.

Acceptance emphasis: primary action is understandable; status is not confused with payment; no misleading totals or complete-history claims; permission-limited viewers do not receive dead links; keyboard focus is visible; primary mobile controls are usable without horizontal page overflow. Use screenshots only when actually captured and inspected; source review is not visual proof.

### Final integration and release candidate (20:20–21:11:30 UTC)

Freeze new feature scope at **20:20 UTC**. Complete actionable fixes and acceptance first. Root runs affected tests plus required workspace typechecks/lint/build checks appropriate to the changed surface, without rerunning broad unrelated suites absent a new reason. Validate the consolidated package using the established release tooling and produce one immutable candidate if checks pass. Do not upload a package for every minor improvement.

Reserve the final **15 minutes** for evidence reconciliation, package manifest/hash verification where applicable, documentation, and a precise handoff. Do not start risky work or a long unbounded test at the deadline. If release infrastructure or panel activation is unavailable, finish local verification/staging and report the activation step as pending. Do not call the active site updated merely because the candidate exists.

## Acceptance checklist and evidence ledger

For each accepted change record: files/scope, observed defect, resulting behavior, relevant test command and actual result, visual check scope if any, remaining limitations, and release inclusion. Do not manufacture aggregate counts or turn historical receipts into current passes.

- Older records are reachable through supported pagination; partial results and loaded counts are described honestly.
- Later-page/refetch failure preserves usable records and gives a retry; first-load failure has a recovery path.
- Filter, record and tenant changes do not mix data or resurrect an old command draft.
- Requested, approved, invoiced and paid concepts remain distinct; amounts/currencies come from server fields.
- Receipt/record reads needed for a command cannot silently become permissive on pending or error; retries recover without unintended submission.
- Existing clinical/financial projections and operation permissions are unchanged; no new sensitive reads occur.
- Turkish primary copy and English counterpart are coherent; no untranslated keys; meaningful empty, loading and error states.
- Relevant state-safety tests pass; affected apps build; actual visual checks are labeled separately from automated/source checks.
- Demo business records, deployed active release and unrelated dirty-tree work are preserved unless a separately authorized later action changes them.

### Checkpoint reported by root, approximately 18:25 UTC

Iteration 1 was completed earlier than its planning allowance. Root reports acceptance of member list pagination, requested/approved amount labels, receipt fail-closed/retry behavior and two-column desktop presentation; provider claims URL pagination, mobile presentation and retry; earnings date fix and release feedback. Root also reports clean independent review and six passing browser checks. These are **root-reported results**, not checks rerun by the planning agent. Exact commands/receipts and package inclusion remain the integrator's evidence to reconcile.

Clinical case navigation is now assigned to Sol; member-help updates are assigned to Luna. Keep these owners and avoid overlapping their locale/help edits. Early completion is not a reason for a release upload or additional cosmetic scope. Retain one consolidated release candidate later in the session.

### Evidence-driven next assignment: understandable clinical and claim guidance

The planning follow-up inspected current Turkish UI, provider/backoffice help and glossary text, and the actual provider `ClaimNewPage`/`Charges` implementation. The following is a bounded professional-language pass, not a global translation/renaming project.

**Sol assignment — repair stale provider claim help against the current journey.** Own only `claims`, `claimNew`, and `claim` sections in provider TR/EN help, with the claim glossary paragraph coordinated separately if needed. Today the list help says **Yeni claim** leads to the case list, but the actual route opens a scoped case-source selector. New-claim help describes service-date inputs and add/remove-line controls absent from the current form; the actual form takes source-derived services, editable quantity and requested amount. Replace that obsolete walkthrough with the controls that exist: choose the eligible case, load more source cases when offered, review the displayed service date, enter quantities/requested amounts, then create a draft. Creation and submission remain distinct. Explain empty-source eligibility using the existing UI's actual criteria and preserve the separate clinical-team handoff. Explain uncertain-result **Yeniden dene** in ordinary terms without instructing creation of another draft; **Bilgileri düzenle** is only the offered refusal path. Do not change command behavior, decimal rules, source eligibility, or currency.

The same Sol review should check provider claim-detail help for unsupported outcome promises. For example, its automatic-review description currently says payment arises after approval; replace this with the verified distinction that approval/readiness precedes invoice and payment steps. Explain that **Faturaya hazır** is neither an issued invoice nor a paid amount. Keep readiness blockers and the actual route to earnings as the next-step guidance. Avoid claims that all approved amounts are immediately invoiceable when readiness can still fail. Document these as behavior-alignment corrections, not cosmetic prose.

**Luna/root assignment — replace only known implementation-language strings after locale ownership is released.** Reserve this explicit key set in TR/EN: `health.case.financialNote`, `health.report.financialNote`, `claims.detail.financialNote`, `claims.detail.clinicalNote`, `claims.lines.askedHint`, `health.stays.reconciliation.intro`, `review.purpose.intro`, and `review.purpose.declinedNote`. Confirm the exact existing stay key before editing. Suitable Turkish meanings are “Bu görünümde yalnızca mali bilgiler gösterilir. Tanı, branş ve klinik notlar yer almaz,” “Bu görünümde raporun klinik özeti, türü ve dosyası yer almaz,” and “Klinik bilgileri görüntüleme işleminiz erişim kaydına işlendi.” Retain precisely which fields are hidden and when access is logged. Replace “sunucudan gelmedi”, “mali/klinik projeksiyon”, “klinik yarı” and “ekran toplamaz” with the information the reader can use. Do not imply missing permission can be bypassed or that a hidden field is absent from the record. Do not erase useful domain rules such as amount limits, immutable submitted versions, or retry semantics.

For provider claim-help purpose, replace “Bütün tutarlar sunucunun; ekran hiçbir toplam hesaplamaz” with a meaningful explanation of requested versus approved amounts and the next invoice step. In backoffice claim help, limit the follow-up to privacy/projection paragraphs (`claim.purpose`, sensitive-access guidance and amount explanation), retaining clinical/mali separation and recorded access. Leave technical configurator/API/import documentation alone; technical language can be appropriate there.

**Terminology boundary:** do not replace `claim` with `talep`. A service request asks for a service; the claim records delivered services for review and billing. Preserve current navigation/action labels, locale keys, route IDs, selectors and status values during this pass. Bridge existing mixed vocabulary once, for example **“Başvuru kayıtları (claim), verilen hizmetlerin değerlendirme ve faturalama kayıtlarıdır.”** The glossary can explain that **Yeni claim** opens a draft in **Başvuru kayıtları**. This makes existing labels intelligible without a partial rename that leaves tours/help inconsistent. A later full terminology decision would need its own deliberate inventory; it is not required to complete this session.

**Acceptance for these assignments:** help names only controls actually present; each action description says whether it saves/submits or only opens a screen; approval/readiness/payment remain distinct; privacy wording does not imply a technical failure; TR and EN agree; existing help/tour coverage checks pass and selectors/labels stay unchanged. Root should render one provider claim-new help panel and one restricted clinical/claim panel where safely available. A light source review plus established help checks is sufficient for bounded copy changes; do not create tests that merely duplicate every sentence.

No additional source changes were made by this planning follow-up. Continue logging integrated test evidence and deliberate deferrals below.

### Milestone reassessment reported by root, approximately 18:45 UTC

All planned feature slices are implemented and frozen substantially ahead of the original time allowances. Independent review found that the loaded open-claim count included `CLOSED_UNPAID`; root reports that this was corrected and regression-tested. Privacy copy, member help and provider help have been aligned; the remaining member-column qualifier was also corrected. No other material review finding was reported at this checkpoint.

Reported evidence, **not independently rerun by Astra**:

- Provider/member/i18n Vitest aggregate passed 51 files / 283 tests at its run checkpoint. Two low-value prose tests were subsequently removed; therefore 283 must not be described as the final-source test count without reconciliation.
- All-workspace typecheck and full ESLint passed. Seven format warnings were addressed; final format verification remains in progress at this checkpoint.
- Focused case validation passed six files / 22 tests; a subsequent count-focused suite also passed. These overlaps must not be summed into a unique aggregate without reconciling test identities.
- Browser checks passed provider claims/billing (four, including the timezone case), member (two), case navigation (three), and read-only medical review / HR privacy / provider billing (three). Broader journey checks initially failed due to old selectors, tour setup or fixture assumptions; four repaired tests then passed. Preserve the initial failures and repair scope in the evidence ledger rather than reporting an uninterrupted first-pass result.
- Root is finishing help/form-preservation and deterministic member-lodging browser checks (three tests), plus final formatting.

**Astra decision:** advance to final integration as soon as the pending acceptance gates pass. The original **20:20 UTC scope freeze is a latest boundary, not a required waiting time**. There is no reason to hold a completed candidate idle or manufacture features to occupy the three-hour window. The authorized work window still ends at **21:11:30 UTC**; report actual elapsed work and actual completion time, never “three hours completed” early.

#### Remaining required work, in dependency order

1. Finish the currently running browser/form-preservation and format checks. Resolve any actual failure; do not rerun broad passing suites merely to consume time. Reconcile the final-source changes after the broad test checkpoint: deleted prose tests, the `CLOSED_UNPAID` fix, qualifier changes and formatting. Use the relevant later passes to support those deltas, and label counts precisely.
2. Close the original acceptance gaps with explicit evidence, not assumptions: mobile no-page-overflow and keyboard/focus behavior on the changed list/case surfaces; filter/URL context after returning from a detail; failed continuation preserving loaded records; restricted clinical display and no extra sensitive reads; help opening/closing without changing form drafts. Existing screenshots/tests may satisfy these—inspect their assertions first. Only run a missing bounded check if the evidence does not already cover it. The deterministic lodging pass is a supporting regression check, not a new lodging feature scope.
3. Freeze source files and generate one new immutable candidate using the established `Build-CelikPanelRelease.ps1` workflow. It builds all three production apps, verifies the Linux amd64 ELF, checks source fingerprints before/after build and packaging, writes the binary manifest/checksum, and creates `source.zip` with generated embedded web assets. Do not modify source while that process runs. Its safety checks and payload exclusions remain in force.
4. Verify the exact candidate's binary/source-archive hashes, inventory and expected app base paths. Confirm generated assets correspond to the candidate and the source archive contains the required root build inputs. Use the established bounded Linux smoke method on this candidate where available; distinguish an ELF format check, startup smoke and application acceptance. A previous candidate's Linux receipt cannot certify this one. Do not bring up production dependencies, run migrations/seed or write business records to obtain smoke evidence.
5. Perform one authorized staging/upload through the established release mechanism, with binary/source archive as required by that mechanism, readback hash verification and an explicit receipt. Preserve the prior immutable candidate. Root must apply existing session authorization; this planning document does not itself extend server-write permissions. Do not restart the panel or mark the candidate activated. If staging is unavailable, retain a locally verified candidate and state the exact missing step.
6. Reconcile the release handoff: candidate version, output paths, binary/source hashes, source fingerprint, actual check scopes, corrected findings, known nonblocking warnings, active release versus staged release, and the precise operator restart/activation step. Update existing release-facing documentation once with a new dated checkpoint, preserving historical evidence. The current runbook mixes historical candidate states and must not be treated as proof of the current active release.
7. If safe read-only access to the existing static/public site is available, identify the observed active asset/version and distinguish it from the newly staged binary. Until a later authorized activation occurs, public checks verify only the currently active release. Browser availability is optional for this observation; lack of panel control is a concrete activation dependency, not a reason to rewrite the UI or repeat tests.

When these steps are complete and no reproducible defect remains, autonomous implementation and acceptance are complete for the agreed scope. Any remaining window can be used for responding to a real newly observed defect or operator activation evidence; it must not be padded with cosmetic churn, repetitive testing, empty polling or a false duration claim. Report completed deliverables and pending activation candidly.

## Exclusions and next steps

No auth redesign, backend business policy, institutional tariff/coverage rules, balance logic, new payments/settlements, database schema, mass refactoring, new product journeys, package upgrades, synthetic record creation, or production activation. Do not add mock functionality to appear complete.

The implementation assignments above are now reported complete; follow the latest milestone's final-integration sequence. Move any newly reproduced material defect ahead of packaging. At completion or the deadline, provide the implemented outcome, validation evidence, candidate location/version, active-versus-staged distinction, actual elapsed work, and any exact remaining activation or customer rehearsal step.

## Final integration — 2026-11-09 18:59 UTC

Scoped implementation and acceptance completed in approximately 47.7 minutes; this is not a claim that three hours elapsed. Astra planning, Sol implementation/review and Luna bounded checks/documentation were used.

All planned feature slices and the subsequently reproduced Help focus defect are resolved. Final Help/replay browser checks passed 7 tests across three apps; draft preservation passed 10 integration tests; shared Help passed 11. Full typecheck, lint and formatting checkpoint results and later delta checks are reconciled in `tmp/bioindex-deployment/demo-usability-ui-checks.json`; overlapping counts are not summed. The initial rc1 build failed on a test-query type option and was not uploaded; rc2 includes the correction.

Candidate `20261109-demo-usability-rc2` passed its own static Linux amd64, archive safety, extracted-source rebuild and Linux lifecycle checks. SFTP upload/readback verified `b00bb8942204d59749d51d1551e2db6147a760e2023171f5bc58df0559f1ce12`. Previous staged binary is preserved at `/3/app/bin/server.rollback-20261109-billing-guidance-rc1`.

Public observation identifies `20261109-workspace-redesign-rc2` as active. Candidate state: STAGED_AWAITING_PANEL_RESTART. No panel restart, database change, migration, seed or hosted business write was performed in this session. Browser acceptance uses synthetic fixtures. Operator restart and subsequent hosted role rehearsal remain separate; see `docs/plan/customer-demo-rehearsal-20261109.md`.

Package build inputs were frozen before build. Release receipts and this delivery documentation were written afterward and are not claimed to be part of the archived source fingerprint. Detailed evidence: `tmp/bioindex-deployment/demo-usability-closeout.json`. No further cosmetic work was added solely to fill the remaining window.
