# Overnight roadmap execution — 10 November 2026

Planning: **gpt-6-astra**. New user-authorized work window: **00:23:16–03:23:16 UTC**, **03:23:16–06:23:16 Europe/Istanbul**. This is a new roadmap pass, not continuation of the completed usability feature slice. Complete as much genuine remaining local work as evidence permits; do not manufacture milestones, wait for the clock, or repeat passing tests merely to occupy the window.

## Evidence-based scope selection

Inspected: master plan §5 and external decisions; ROADMAP current snapshot, PC-05/06 calendar requirements, M8–M11 and M10 package tables; WP-I10-01/02/03/04; HF-01 remaining-local completion judgment; load-testing runbook and harness; existing problem-code AST guard; logging/notification code; retained calendar checker. Status labels alone are not completion evidence.

| Area | Actual remaining meaning | Overnight disposition |
|---|---|---|
| M0–M7 / core health, finance and lodging | Implemented; numerous older “next” entries are superseded by later acceptance | Do not rebuild completed workflows. Reopen only a reproduced defect or an explicitly incomplete retained acceptance gate. |
| HF-01 L1–L9 | Explicit final local completion, 14 October; bank mappings/production acceptance separate | No local HF backlog inferred from historical tables. Do not invent bank semantics. |
| PC-05/06 calendar | Hotel historical gate passed; health 30 October gate previously future/pending | Retrospective read-only verification is now actionable. Existing checker requires actual historical job/report evidence, not today's date alone. |
| I10-04 | Bounded authority/session/password/scanner packages completed; general identifier/log/audit review remains partial | Highest-value independent Sol review and concrete-fix stream. |
| I10-02 | Harness exists; four real workflows previously verified; five-flow smoke and server-side measurement/capacity remain incomplete | Bounded harness audit and disposable-environment smoke preparation/execution. No live customer load or invented capacity claim. |
| I10-01 | Source format, stable keys, semantics and webhook consumer unknown | Do not invent HR/vendor adapter or webhook API. Existing import pipeline can be verified independently. |
| I10-03 | Owner-deferred; full restore requires designated source/restore target | No global host changes, restore or VM provisioning tonight. |
| I10-05 | Named pilot, participants and signed UAT required | Technical evidence can improve; cannot sign owner acceptance. |
| M8/M9/M11 | Fiscal/accounting explicitly deferred; interfaces/external data needed; MVP+1 planned | No speculative integration or new product scope. |

The historical six missing Turkish problem messages are already present, and `internal/platform/httpx/problem_catalog_test.go` already parses Go AST to enforce literal-code coverage. This is not an unfinished implementation packet.

Root reports new public read-only evidence at **00:23:56 UTC**: health OK, readiness ready, all three live app asset hashes match `20261109-demo-usability-rc2`. Activation has occurred since the previous closeout. Preserve previous staging evidence as history; current deployment summaries need correction. Root confirms the user's selected external synthetic customer-test destination is **bioindex.net**. Do not invent another missing site or require the historical six-binary/systemd topology when the deployed profile is CelikPanel. Activation resolves the external-site availability blocker; consolidated target acceptance, participant setup and institutional signoff remain distinct and must be assessed against this actual target.

## Parallel work packets

At most two substantial independent **gpt-6-sol** streams plus root acceptance. **gpt-6-luna** handles bounded documentation/checks when a slot is useful. Astra replans. Root serializes isolated DB/runtime access and controls shared files. Preserve the dirty tree; no reset, clean, stash, credential disclosure, production writes, migration/seed on durable data, root/global host changes or unsolicited third-party contact.

### O1 — Identifier and operational-error disclosure boundary (Sol, first priority)

**Why real:** WP-I10-04 explicitly retains incomplete encrypted-identifier/general-log/audit review. `internal/platform/logging/logging.go` configures a generic JSON handler; safety depends on actual call sites. Notification delivery passes adapter errors/details into delivery/outbox handling, so downstream sanitization must be traced rather than presumed missing or safe.

**Ownership:** initially read-only inventory of `internal/platform/logging`, `internal/platform/httpx`, `internal/platform/mail`, `internal/platform/outbox`, `internal/notification/application`, notification channel adapters, and people/import error sinks. Reserve exact edited paths with root before fixes; do not duplicate the broad completed auth/claim authority campaigns.

**Work:** map a finite source→error/log/audit/response chain for encrypted identifiers/import validation and notification failure handling. Inspect existing sanitization/tests first. Use synthetic sentinels for email/identifier, token, clinical text and connection-string-like input; reproduce any actual exposed value through the production error path. Repair only demonstrated disclosure, preserving useful fixed error codes, correlation, retry classification and bounded diagnostics. Do not blindly suppress all errors or add a global regex that changes every log without a contract.

**Acceptance:** exact tested sinks contain no synthetic sensitive sentinel while retaining allowed operation/error context; HTTP refusals and retry/permanent-error classification remain correct; focused tests and affected Go static checks pass. Report inspected-but-safe paths as review evidence and unreviewed sinks explicitly. Independent Sol/root review checks the final diff. No new vulnerability may be claimed solely because a logger accepts an `error` value.

### O2 — Load harness and five-flow evidence gap (Sol, parallel)

**Why real:** WP-I10-02 and `docs/runbooks/load-testing.md` state five-flow live smoke is pending. `tests/load/scenarios.js` already implements staging/validation/cancel, not apply. Import apply/adapter workload depends on I10-01; do not expand it arbitrarily.

**Ownership:** `scripts/load/*.mjs`, `tests/load/{model.mjs,model.test.mjs,client.js,scenarios.js}` and focused new harness tests; root owns runtime execution. No overlap with O1 runtime logging/notification paths. Reserve runbook edits after implementation with the documentation owner.

**Work:** inspect fixture validation, credential/output handling, workload selection, process failure/summary recording, bounded polling/cleanup and exact reconciliation against current APIs. Run existing model tests. Identify concrete outdated contracts or holes and repair them with meaningful synthetic tests. Prepare a reproducible five-flow smoke against an **existing designated disposable** project target. It must not stage imports, create/cancel requests or hold/release inventory on the durable demo merely because the harness historically used it. Root can execute on isolated fixtures if the existing test provisioning supports it; do not spend the session building a new infrastructure stack.

**Acceptance:** all five workflows are explicitly included, role preflight precedes mutations, import rows reconcile then cancel without apply, owned request/hold cleanup completes, balances/inventory compare exactly, output includes actual workload/source/fixture identity and exit status with no credentials/bodies. A successful one-iteration smoke is functional evidence only. If no isolated target is available, deliver validated harness corrections/preparation and state execution pending; do not call five-flow smoke complete. Full-load/data/session targets and missing server telemetry remain open.

**Optional bounded continuation:** if O2 finishes with no material defect and no isolated run dependency, inspect existing worker `outbox backlog` logging against the runbook's server-side evidence requirement. Propose a minimal aggregate-only evidence contract before coding. Do not add a metrics platform, monitoring service or invented SLO measurements. Root/Astra decides whether this has sufficient value within the remaining window.

### O3 — Retained health calendar acceptance (root; Sol diagnosis only if needed)

Reuse `tests/e2e/real-pc05-calendar.spec.ts`, its config/model and the original ignored private baseline. The checker supports a later read: `jobWindows(eligibleUtcDay(dueDate))` queries the historical successful scheduler window, then compares exact retained settlement/payment identities and amounts and finds corresponding tenant/provider reconciliation reports. It permits no replacement episode or forced job.

Run only with existing authorized local read access; credentials/baseline values remain out of output. Do not change clock, scheduler config, due dates or payment records. If actual 30 October evidence exists, close precisely that retained health gate. If the eligible day elapsed without a successful job, record **NOT VERIFIED**, not a time-based PASS and not a code defect. A missing local runtime/access dependency does not block O1/O2. Model-test changes require a demonstrated checker defect, not relaxing matching criteria to obtain green.

### O4 — Current roadmap/deployment truth (Luna, bounded)

Known precise correction: current summaries in `docs/runbooks/deploy-bioindex.md` and `BIOINDEX-SUNUCU-KURULUM.md` still describe restart pending and `workspace-redesign-rc2` active. Update them using `tmp/bioindex-deployment/demo-usability-staging-live-check.json` timestamp/hash evidence. Keep the original closeout unchanged as historical staging evidence. Reconcile `customer-test-guide.md` / release current summaries with bioindex.net as the already-provided external test destination and the actual CelikPanel profile. Remove obsolete site-not-provided or six-binary/systemd prerequisites from current blockers while retaining historical records. Do not infer UAT or institution acceptance from a health probe; enumerate only genuinely unverified target/participant acceptance items.

After O1–O3 actual results, add a dated concise current-work checkpoint to ROADMAP and relevant WP/runbook, preserving historical entries. Distinguish implemented, locally verified, remotely observed, pending external input and owner-deferred. Do not rewrite the 2,000-line history or label all ACTIVE work DONE. Root supplies exact receipts; Luna must not infer test counts or replace failed attempts with an all-green narrative.

## Timing and acceptance integration

- **00:23–00:45 UTC:** dispatch O1/O2, Luna's current-summary correction, root retrospective calendar preflight. Send early concrete findings, not just a large inventory.
- **00:45–01:45:** implement reproduced O1/O2 findings; execute targeted tests and isolated smoke if safely available. Root runs calendar check independently. Finish finite reviews if no defect exists; switch to the next evidenced packet rather than invent changes.
- **01:45–02:30:** independent cross-review, affected native/frontend checks and evidence reconciliation; resolve genuine failures. Decide any further bounded packet from actual remaining evidence. No new broad auth/business/integration architecture.
- **02:30 onward:** freeze substantial scope early enough for final checks. If runtime source changed and acceptance passes, prepare one consolidated immutable candidate with established tooling and exact source fingerprint. Existing deployed usability release need not be rebuilt for docs-only work. Stage/activate only under root's existing authorization; never assume this planning file grants new remote privileges.
- **By 03:23:16 UTC:** finish coherent accepted work, reconcile statuses, report actual outcomes and residual dependencies. Do not call a three-hour window fully used before its end; do not pad work to fill it.

Root acceptance requires: focused behavior tests for each actual change; no regression in exact money, tenant/role scope, retry or audit semantics; no durable business mutation; clear cleanup of owned disposable artifacts; independent review of substantial changes; accurate final-source versus historical evidence. Full CI, full capacity, disaster recovery, external pentest and formal UAT remain unclaimed unless their actual required evidence is obtained.

## Initial ledger

- Planning audit complete; O1/O2 are proposed executable scopes, not delivered features.
- Root-reported live usability RC2 activation observed at 00:23:56 UTC; previous staged-only state remains historically valid.
- Luna identified two concrete stale current deployment summaries; correction pending.
- Health calendar retrospective preflight completed by root: existing helper queried local PostgreSQL 18 read-only for the retained health due date 2026-10-29 / eligible day 2026-10-30 and returned `{windows:[]}`, exit 0. Exact health calendar gate is **NOT VERIFIED** because the required historical day has no successful `billing.reconcile` job. Receipt: `tmp/pc05-calendar-20261110-readonly.json`. No API/scheduler startup, clock change or business write occurred; earlier hotel proof is untouched. Do not run downstream checks to manufacture a pass. A future separately designed operator window can establish new acceptance, but cannot retroactively satisfy the retained October gate. O3 is complete as a truthful evidence assessment; implementation streams continue independently.
- No implementation, tests, business writes or remote mutations were performed by Astra in this planning pass.

## 00:37 UTC reassessment — continue substantive roadmap work

Root reports O1 fixes frozen for independent review and a native six-package campaign running; O2's isolated five-flow run exposed login 429 handling (bounded Retry-After added) and a strict import-row reconciliation failure under diagnosis; O4 current-document corrections are near frozen. Ten hosted role accounts now pass basic login/me/tenant-switch/protected-read/logout across an initial and retry run; the final two needed roughly two minutes after initial 429 responses. Receipt: `tmp/bioindex-deployment/overnight-20261110-live-login-composed.json`. This is basic access evidence, not completion of role-specific work pages. Existing shared-role selection and verbally supplied demo password are user-approved; do not add a personal-account/owner-signoff prerequisite to this limited demo.

### O5 — Hosted read-only role journeys (root + a free Sol for harness/diagnosis)

This closes an actual remaining target-acceptance gap while local fixes are reviewed. Use the current customer-demo guide as a **journey manifest**, not as proof its local UUIDs also exist on bioindex.net. Reuse hosted records found through permitted list APIs; preserve the distinction between a known demo-guide record and a different hosted synthetic example. Absence is a fixture/readiness finding, not permission to manufacture data.

Verify one bounded journey per role:

1. Administrator: programs → published plan detail → relevant contract/tariff detail; compare visible state/dates, no edits or evaluation command.
2. Member: own person/entitlements → reimbursement list/detail where available → bookings list; mobile rendering, exact amounts/units, no foreign-person data or submit/upload.
3. Clinical provider: request list/detail → permitted case/stay/report sections; loading/error/projection behavior, no new case/admission/report or clinical mutation.
4. Provider billing: claims list/detail and permitted readiness → earnings → existing invoice/batch detail and available preparation reference reads. Distinguish approved amount, invoice readiness, allocations and payment. No creation/submission/cancellation or download/export generation.
5. Financial reviewer: relevant worklist and existing reviewable/decided batch/detail; financial fields visible without clinical diagnoses/narrative, no assignment/decision/step-up command.

Use a read-only network guard for business routes; permit only explicit login/session selection/logout operations and necessary GETs. Do not open automatic tours that guide write actions. One session per role should cover its whole route set; respect bounded Retry-After and avoid concurrent login bursts or repeated denial testing. Inspect screenshots/DOM at desktop and a narrow member/provider viewport; capture console/network failures and known fixture absence without recording credentials/clinical payload dumps. Compare relevant record status/membership/amount fields before and after where possible; auth/audit changes are legitimate and do not mean business mutation. Root owns hosted execution and credentials; a Sol may own a finite reusable harness and diagnose a reproduced route defect.

Acceptance: route/role/version/viewport/result matrix, expected denial/projection evidence, no business mutation sent, no unexpected amount/state drift, actual inspected screenshots, and precise fixture limitations. This can close the hosted **read-only demo journey** gate; it cannot certify hosted writes, upload/scanning, recovery, formal UAT or the new local O1 backend changes until a new candidate is deployed. Do not rerun the completed ten-account baseline except the sessions needed for this new coverage.

### O6 — Remaining ordinary operational-error sinks (next Sol after O1 review)

`I10-04-operational-disclosure-report.md` explicitly leaves ordinary outbox errors and identity audit persistence failures outside O1. Source inspection confirms `internal/platform/outbox/dispatcher.go` stores `truncate(err.Error(), 500)` for ordinary handler failures and logs raw DB mark/defer errors; `internal/identity/infrastructure/postgres/audit_sink.go` logs raw errors for begin/write/commit. These are concrete unreviewed source-to-sink paths, not a reason to reopen every authentication boundary.

Reserve those exact files/tests after the current O1 owner/reviewer releases them. Trace representative real producers into durable `last_error_message` and identity failure logs; inject synthetic database detail/body/token markers through production paths. Fix confirmed disclosure with a defined safe diagnostic contract (fixed classification/code/type, allowed correlation identifiers), preserving retry/permanent/exhaustion behavior, handler execution and transaction/logout semantics. Do not stringify wrapped errors under a different key, erase useful fixed codes, or weaken assertions to obtain passing tests. Root serializes PostgreSQL tests on isolated fixtures. Independent review checks representative normal/transient/permanent cases and confirms no raw sensitive marker reaches logs or durable failure text. Historical rows are out of scope; no live scrub or schema migration.

Prioritize O5/O6 over speculative telemetry infrastructure. Load server-side SLO measurement remains genuinely incomplete, but a collector without a designated measured run would not close capacity acceptance. Continue O2's strict reconciliation diagnosis rather than relaxing it or silently dropping import from the five-flow result.

### Explicit finite residual for later selection

The member-document report records a real, still-open canonical signed-URL UUID/storage-date inference channel after identical-byte deduplication. This is materially different from raw operational error leakage. Do not claim it closed by O1/O6 or silently accept it. A safe repair may require a document delivery/proxy/storage contract and compatibility/performance decisions; first produce a bounded source/contract assessment if O5/O6 and O2 finish with substantial time remaining. Do not replace signed URLs, add public download endpoints or change storage layout opportunistically near the deadline. No new external security scanning or broad auth rewrite is needed to progress the current packets.

## 00:52 UTC next packet — clinical/document diagnostic disclosure

Root reports O1/O6 native and independent checks passed. O2 first completed its private five-flow run (15/15), then independent review found bounded CLI timeout, failed-login tenant-switch cleanup and physical output-path junction escape issues; fixes and final rerun remain in progress, so the earlier 15/15 is not final-source acceptance. O5's hosted five-role desktop/phone read-only proof is running. Continue meaningful local work with O7 below; do not reopen the completed usability surface or force hosted business writes.

### O7 — Clinical and document error sinks (Sol implementation, independent Sol/root review)

**Source evidence:** raw wrapped errors still reach logs at `health/transport/http/handler.go`, `claim/transport/http/handler.go`, and `document/transport/http/handler.go`; document storage-unavailable errors have a separate 503 log path. `health/application/service.go::recordDenial` and `claim/application/service.go::recordDenial` also log raw audit-persistence errors. Existing comments in health/document HTTP fallback paths assert that errors carry no clinical data, but do not restrict a wrapped driver error's Detail or an object-store error's URL. These are concrete remaining sinks in the same WP-I10-04 privacy obligation.

**Exact ownership:** those five production files and adjacent focused test files. No changes to O1/O6 outbox/identity files, shared logging architecture, schema, authorization, business rules or storage layout. Use the established safe error-type/request-correlation pattern where applicable. Add `internal/report/transport/http/handler.go` only as a separately reported small extension after the five-file scope passes, because its export/report fallback has the same raw error sink.

**Reproduction:** inject wrapped `pgconn.PgError` carrying synthetic clinical-note/access-reason markers into each handler fallback and denied-access audit failure path. For documents also inject a synthetic object-store error containing a signed-URL-like token or filename through the storage-unavailable wrapper. Exercise the actual handler/service boundary, not just a newly extracted formatter. Confirm both logs and HTTP response exclude markers. Do not inspect real clinical data or live error logs.

**Repair:** retain fixed operation name, request correlation where present, safe error type and existing response status/code; omit free-text wrapped errors. Preserve existing 403/404/428 refusal distinctions, storage retryable 503, generic 500, rollback/separate denied-audit behavior and no new clinical access. A failed denied-audit write must not become a successful read, suppress an intended refusal or introduce a new transaction. Do not alter user-supplied access reason storage in the authorized audit record; this packet concerns unintended diagnostic copies.

**Acceptance:** synthetic markers absent from every targeted log/response, allowed diagnostics still useful, expected mapped status/codes unchanged, denied-access behavior tested on isolated fixtures where needed, focused package tests/static checks pass, independent review confirms the final source and enumerates remaining unreviewed modules. No historical log scrub, no broader “all logs safe” statement and no full security-certification claim. This packet closes a named clinical/document diagnostic boundary; it is not a generic endless logger cleanup.

### Signed-URL residual refinement from current source

`document/application/read.go` currently returns `/api/v1/documents/{logicalId}/bytes` when `storage.Local` is true, and `OpenLocalBytes` repeats download authority before opening bytes. The canonical-key exposure remains in the non-local S3 `PresignGet(object.ObjectKey)` branch. Therefore do not describe the old S3 residual as automatically exposed by the current local-storage CelikPanel profile, nor as globally fixed. Record profile-specific applicability after verifying the actual configuration through existing safe evidence; never dump credentials. Extending the local proxy to S3 changes delivery/expiry/performance semantics and is not a small rename. O7 is the preferable immediate implementation; any S3 repair needs a separate reviewed contract.

## 01:00 UTC next product packet — payer desk record reachability

Root reports O2's final 17 Node tests / 15 smoke checks accepted independently; O7 is underway. O5 passed four hosted roles / 40 views, while financial-review service-label lookup returned 403 and is receiving a permission-gating correction. That real hosted finding takes precedence over new work. The following source-proven list gaps are independent of O7 and directly affect PC-03/PC-05 payer review; they are not another generic security audit.

### O8 — Backoffice claim list continuation and recovery (Sol)

`web/apps/backoffice/src/claims/ClaimListPage.tsx` already accepts URL `status`/`cursor` and requests `limit: 50`, but renders **no continuation control**. Thus records beyond the first page are unreachable through this list even though the API/hook supports them. Its filter omits SUBMITTED, AUTO_ADJUDICATED, INVOICED, BATCHED, SETTLED and CLOSED_UNPAID; a background read error replaces loaded rows and supplies no retry. The provider counterpart was corrected in the previous slice; the institution review desk was not.

**Ownership:** ClaimListPage and focused tests; `claims/queries.ts` only if required for retained page behavior. Root owns the small `router.tsx::claimListSearch` change to avoid overlapping the financial lookup fix or O9. Existing `claims/names.ts` already guards member/organization lookups—preserve those guards and avoid needless edits.

**Implement:** expose the existing server cursor through accessible Next/Previous or equivalent bounded navigation, keep filter/cursor in the URL, clear cursor on filter changes, and preserve normal browser history/return from detail. Offer all actual ClaimStatus values with existing localized names; reject/normalize invalid URL status safely. Differentiate a filtered/terminal empty page from no records. Retry first-load and next-page/refetch failures; retain last successfully loaded rows only within the same actor/tenant/filter context and clearly identify retained content. Do not add totals guessed from the loaded page, change money or decisions, or introduce backend pagination.

**Acceptance:** a mocked >50-row response makes page two reachable; forward/back URL behavior and detail-return preserve context; every contract status can be selected; status change resets cursor; failed next/refetch keeps correctly labeled known records and retry recovers; actor/tenant/filter change cannot display old-context rows; restricted name permissions cause no extra lookup requests; keyboard controls and narrow layout remain usable. Run affected claim/list tests, backoffice typecheck/lint and a local read-only desktop/mobile check. No durable fixtures or commands.

### O9 — Settlement and reimbursement desk continuation (next finite Sol slice)

After O8 is accepted, apply the same verified interaction pattern to `billing/SettlementListPage.tsx` and `billing/ReimbursementListPage.tsx`, with `billing/queries.ts` only as needed and root-coordinated router validation. Both currently request only one page; their local `useState(search.status)` captures the URL once, so later navigation/back changes can lose filter meaning. API-client `SettlementListQuery` and `ReimbursementListQuery` already provide cursor/limit support. Do not alter the API or financial commands.

Preserve existing mobile cards, exact requested/approved/paid/payable server amounts and DRAFT reimbursement exclusion. In particular, a page containing only excluded drafts must still expose continuation if the server has another cursor; “no visible rows on this page” must not imply no submitted records exist. Add URL-synchronized status and accessible continuation/retry with the O8 context-safety criteria. Separate focused tests must prove the draft-only page edge and settlement status back navigation. Complete one coherent page if time/resources become constrained; do not partially refactor every billing list.

### O10 — Earnings count meaning (Luna, bounded two-locale edit)

Root's inspected mobile earnings screenshot shows “5 claim” above status counts of six approved plus four invoiced. Source inspection resolves the meanings: the header uses `invoiceableClaimIds.length`, while table rows use `byStatus[].claimCount`. This is a **confirmed ambiguous label**, not proof of an arithmetic defect. Change only `billing.provider.invoiceableCount_one/_other` and English equivalents to explicitly say “Faturalanabilir {{count}} başvuru” / “{{count}} invoiceable claims,” consistent with established surrounding terminology. Coordinate locale ownership. Preserve numbers, financial logic and selections; do not calculate a new total. Inspect an existing fixture showing different invoiceable and overall status populations to verify the distinction. No sentence-mirroring test suite is needed.

O8 is the highest-value next substantial product packet after the hosted financial lookup fix. O9 follows if capacity remains. O10 can run independently in a free routine-work slot. These close demonstrable record-access/usability defects while the current security changes receive final acceptance; they do not require a new owner ceremony, personal accounts or hosted business writes.

## 01:13 UTC selection — O11 payer batch list, not a sweep of every list

Root reports O7 native verification passed 166 top-level / 246 including subtests; O8 is finishing read-grant revocation and mutation-invalidation compatibility fixes. O9 remains next in its reserved shared-file sequence. Source inspection confirms one additional high-value finite continuation defect in the **payer batch review list**, the final review entry in the documented customer demonstration. Choose it ahead of reconciliation history; do not expand this into every paged collection.

### O11 — Payer batch review reachability (Sol, strictly after O9 shared-file release)

`billing/BatchReviewListPage.tsx` calls `useBatches` with status only and never uses `nextCursor` or offers retry. `useBatches` defaults to 100 rows. The page hides DRAFT batches, so a first page consisting only of provider drafts can falsely appear to contain no submitted work even when another server page exists. Unlike O9, its status is already URL-synchronized; preserve that behavior. Router `statusSearch` currently discards cursor.

**Ownership:** `web/apps/backoffice/src/billing/BatchReviewListPage.tsx`, a focused adjacent test file, and a narrowly scoped batch-list search validator in `web/apps/backoffice/src/router.tsx`. Touch `billing/queries.ts::useBatches` only if required after O9's owner explicitly releases it. Do not modify the shared generic `statusSearch` in a way that changes unrelated routes. Reuse accepted O8/O9 interaction patterns without a broad new pagination abstraction.

**Final ownership clarification:** root owns all router-validator edits; page authors supply their exact typed search contract and own only components/tests plus explicitly reserved hook changes. A small billing-local helper is warranted only if O9 already exposes identical cursor/history/retained-page mechanics across its two pages: extract that proven mechanism once and reuse for O11 after O9 acceptance. It must take an explicit context identity (actor, tenant, read authority and filter), clear retained data on context change, and leave permission decisions, query keys/invalidation, DRAFT filtering, API types and page copy with each caller. Do not centralize financial permissions or introduce a general framework. If extraction would require reworking an accepted page, straightforward duplication is safer within this bounded release; consolidate later when actual maintenance justifies it.

**Implement:** validated URL status/cursor; user-operated continuation and history/back behavior; filtered and page-empty wording; retry for first/later/refreshed reads with truthful retained-content guidance. A DRAFT-only page must still offer server continuation. Keep DRAFT records hidden, retain the current Submitted/Under review shortcuts, `batch-result`/`batch-empty` tour anchors where semantically correct, existing responsive cards/table and exact submitted totals.

**Authority/invalidation constraints:** the route's existing read grant is `invoice.read`; `batch.review` controls review versus view guidance, not permission to read the list. Do not replace it with a guessed grant or hide read-only viewers. Preserve `useReadContext` and the query prefix `['billing', tenantId, 'batches', ...]` so existing batch command invalidation still refreshes the list. Retained data must clear on actor/tenant/read-authority/filter changes; no late page may restore data after access loss. Reading, navigation and local filters must never send a review/decision command.

**Acceptance:** page two is reachable beyond the 100-row first page; DRAFT-only first page plus `nextCursor` reaches a submitted batch; terminal filtered page gives an accurate empty state; shortcut/filter changes reset cursor; browser history and return from batch detail retain context; failed next/refetch retains only same-context known rows and retries recover; read-only viewer still opens details without review capability; permission loss clears retained rows; existing query invalidation and tour anchors continue working; focused tests/typecheck/lint and one local read-only narrow/wide check pass. No new money calculations, fake batches or durable mutations.

### Reconciliation disposition and release buffer

`ReconciliationListPage.tsx` genuinely still has local scope/status state and no continuation. Record that as a remaining usability gap; it is lower priority than the payer's direct review queue and does not repair the absent October scheduler evidence. Do not add it automatically to O11. After O11 acceptance, root reassesses time and release verification before opening any further product slice.

Reserve enough time for independent review, integrated frontend checks, source freeze, one consolidated candidate, exact archive/Linux checks and SFTP readback/rollback. Root confirms there is **no verified remote restart capability** in this window: a newly staged candidate must be reported as staged with operator restart pending, while live usability RC2 remains the observed active version until new evidence proves otherwise.

## Candidate frontend preview against active API — approved bounded verification option

**Astra judgment:** worthwhile and appropriately bounded after the consolidated build. Serving verified candidate HTML/static assets only to a disposable test browser, while using the real existing hosted API, can verify the financial lookup permission fix and the new list/navigation/mobile behavior. It changes neither hosted application files nor API responses. This is **candidate frontend preview against active RC2 API**, never proof that the new release is active or that its backend fixes work on the host. Keep ordinary active-release observations and this preview in separate receipts/screenshots.

**Ownership:** one Sol may implement a small preview helper alongside the existing hosted read-only harness after its current assignment completes. Root alone supplies credentials, chooses the exact immutable candidate and executes. Do not add a development server, change DNS/hosts/proxy settings, install certificates, modify the hosted CSP, or create a reusable unrestricted browser proxy.

### Mandatory interception boundaries

1. Bind to the exact named HTTPS origin and exact candidate manifest/path; verify local asset hashes before use. Enumerate allowed files from that candidate's three web payload inventories. Reject absolute/parent traversal, decoded traversal, alternate separators, symlinks/reparse escapes, unknown files, and source files outside the immutable release directory. Do not serve arbitrary workspace files or follow request-derived filesystem paths.
2. Intercept **GET only** for exact app document routes being tested and exact manifest static assets. Map app HTML to the correct `/`, `/portal/` or `/uye/` build. An explicit allowlist of SPA route patterns/selected paths determines document fallback; never fulfill arbitrary unmatched URLs with `index.html`. Preserve query semantics for navigation while matching only the normalized path; fragments are client-side. Allow known static query strings only if their use is established by the build.
3. **Never intercept or rewrite API, auth/session, health, document-byte, upload, signed-storage, export, WebSocket or service-worker requests.** Apply API exclusions before document fallbacks; assert response provenance so a mistakenly fulfilled `/api/...` fails the run. API requests remain real network calls with the original method/body/headers. No response fixtures, changed status codes, synthesized permissions, or injected cookies/tokens. Do not follow redirects to a new origin silently.
4. Create a fresh isolated browser context with service workers blocked and no existing cache/storage. Do not reuse the user's browser session. Serve candidate static responses with correct MIME types and `Cache-Control: no-store`; do not rewrite candidate JavaScript or relax browser security to make it work. Prefer preserving existing document security headers when obtaining the active app document, replacing only its verified HTML bytes and content metadata; do not carry stale content encoding/length or validators. A CSP incompatibility is a finding, not a reason to remove CSP.
5. Retain the existing business-write guard as the first authoritative network policy. Only exact approved login, tenant/session selection and logout requests may use mutating methods. All business POST/PUT/PATCH/DELETE fail closed, including unexpected frontend background actions. No uploads, downloads/exports that mint links, eligibility evaluations, assignments, decisions or new records. Enforce exact origin and redirect boundaries on outgoing requests; preserve required same-origin asset/API behavior. If an external prerequisite arises, stop that route and classify it rather than widening the policy.
6. Keep credentials/session cookies/CSRF/body contents out of traces, HAR, screenshots, console dumps and receipts. Disable tracing/HAR. Capture only allowlisted aggregate request outcomes and sanitized UI screenshots after login. Root uses one paced session per role with the existing bounded Retry-After behavior. Record any blocked write as a failed preview scenario, not a harmless success.

### Finite verification and evidence

Use only the affected financial reviewer route and O8/O9/O11 list pages plus a representative member/provider regression if needed. Assert the financial reviewer no longer requests the unauthorized service lookup; preserve the live denied permissions rather than granting them. Verify actual route load, display, responsive layout, accessible continuation/filter controls and navigation against real returned records. If live data lacks a second page or a draft-only page, record that limit and rely on the local focused tests for those branches; do not rewrite API responses to manufacture them.

Receipt must state candidate version and manifest/source/asset hashes, active API version evidence, exact tested routes/roles/viewports, intercepted static path count/hash matches, real API request outcomes, business-write guard violations (zero required), screenshot inspection scope, and limitations. Compare relevant loaded business fields before/after if already supported by the harness. No blanket backend/no-mutation claim beyond observed requests and comparisons.

Completion requires candidate assets actually loaded (not the active cached bundle), real APIs untouched, no business writes, affected page checks passing and safe context cleanup. Independent review should check the origin/path allowlists, policy ordering, redirect behavior and manifest-to-file validation before root executes. This preview supplements local tests and package checks; SFTP readback still only proves staging, and post-restart acceptance remains pending until an operator restarts and the active hashes are re-observed.

## Priority correction — O12 exact decimal money display

Root reproduced a real shared display defect through `web/packages/i18n/src/format.ts::formatMoney`: it converts API decimal strings to `Number` before formatting. Valid `numeric(20,6)` values lose cents: `99999999999999.99` displays `99.999.999.999.999,98 TRY`, and `90071992547409.91` displays `90.071.992.547.409,90 TRY`. This takes precedence over any further list expansion. O9's realistic-amount tests remain valid but do not cover this defect. Freeze new feature scope after O12 and the currently accepted packets; preserve ample package/review time.

### Scope and implementation contract (Sol)

Own `web/packages/i18n/src/format.ts`, `format.test.ts`, and one bounded actual-browser verification if existing test tooling supports it. Keep the public signature and two fractional digits, locale grouping/decimal/digit/sign behavior, uppercase ISO code suffix, null/undefined/empty handling and existing finite numeric input behavior. This is **display formatting only**: no monetary calculation, server value, storage precision, approval amount or business rounding rule changes. Do not modify `formatNumber`, date functions or all call sites.

String input must retain its decimal precision until the final two-digit display rounding. Do not use `Number`, `parseFloat`, unary plus or multiplication on the original API decimal string. A portable bounded decimal parser plus exact integer/string rounding and Intl locale parts/BigInt grouping is an acceptable approach. If choosing Intl exact-decimal-string formatting, verify it in the actual supported browser runtime as well as Node; a TypeScript cast or Node pass alone proves no browser support. Do not add a large decimal dependency for this finite formatter.

Preserve the existing Intl default rounding meaning for display: halfway values round away from zero (`halfExpand`), carry crosses the integer boundary correctly, and the displayed negative-zero behavior is deliberate and compatible with existing numeric formatting. Locale-specific minus signs, grouping conventions and non-Latin digits must remain intact; do not assume every locale is Turkish with different punctuation. Keep numeric inputs on the current finite-number path if appropriate; their lost precision before entering this function cannot be recovered and must not be falsely represented as repaired.

Use explicit bounded parsing/work limits so pathological strings or exponents cannot allocate enormous BigInts/strings. Fully support the existing canonical API range (14 integer and up to 6 fractional digits, including values that round to a 15-digit display integer). Inspect callers/tests before narrowing historically accepted noncanonical forms; document a small deliberate input grammar and invalid/out-of-bound behavior rather than silently interpreting malformed text as zero. No arbitrary low bound may reject a valid API amount. Exponent support, if retained for compatibility, must be bounded; do not expand enormous exponents.

### Required meaningful tests and acceptance

- Exact reported regressions in `tr-TR`: `99999999999999.99` → `99.999.999.999.999,99 TRY`; `90071992547409.91` → `90.071.992.547.409,91 TRY`. Include negative counterparts and the maximum-scale `99999999999999.999999` carrying to `100.000.000.000.000,00 TRY`.
- Two-decimal rounding boundaries from decimal strings: `1.004999`, `1.005000`, `1.005001`, negative counterparts, `9.995000` carry, `0`, `-0`, tiny positive/negative values and signed zero after rounding. State/test the chosen compatibility semantics for negative zero.
- Normal existing callers: integer/fractional strings, numeric 1250/99.5 and negative numeric values, null/undefined/empty, nonfinite numbers, invalid strings, uppercase currency suffix and unknown ISO-like code handling. Include bounded pathological input/exponent refusals for the chosen grammar.
- `en-US` and `tr-TR` exact output; a locale with non-Western grouping such as `en-IN`; at least one non-Latin digit/minus/bidi case compared with Intl parts semantics for a safely representable counterpart. Do not strip locale literals merely to make assertions simple.
- A real supported-browser check of the **actual exported formatter/build**, including both large regression amounts and a rounding carry, must agree with unit tests. If a portable path is used, exercise it directly; do not test a handwritten duplicate of the algorithm in `page.evaluate`.
- A representative existing billing/list rendering test confirms a large server string reaches the shared formatter unchanged and shows the correct cents; reuse a focused existing test rather than broad UI fixture churn. Existing focused i18n tests, affected app typechecks/builds and static checks pass.

Independent review must examine parser bounds, negative/carry handling, locale assembly and absence of floating-point conversion on the string path. Final report calls this a shared money **display** correction, not a ledger rounding change. No live business write or artificial hosted financial fixture is needed. Root consolidates it into the new immutable candidate only after these checks.

## Final scope disposition — release acceptance only

No further feature packet is authorized by this plan's final phase. Root reports:

- O8/O9 final same-actor scope-cache correction uses `directoryContextKey` while preserving existing invalidation prefixes; focused 20/20 pass, independent review still running at this checkpoint.
- O11 batch review list frozen, 8/8 focused tests passed.
- O12 exact decimal-string display independently approved; 11/11 tests and actual Chromium verification passed, including valid 14-integer-digit cent regressions. This is display correctness, not changed ledger arithmetic.
- Integrated local browser checks passed 3/3 in 15.9 seconds and all eight workspace typechecks passed. Full Vitest with two workers and full ESLint are running; their outcomes must be recorded before acceptance, not assumed.
- Earlier O1/O6/O7 native/review evidence, O2 isolated five-flow evidence and O4 documentation remain the reported bounded results above. Compose evidence carefully; do not sum overlapping tests or claim one full clean run where there were correction/retry runs.

### Candidate preview disposition: NOT RUN

The earlier conditional preview approval required strict origin/redirect enforcement. Investigation found that the installed Playwright `route.continue`/`route.fallback` follows external redirects without re-entering the route guard; reacting after navigation cannot guarantee that boundary. Therefore the proposed static-overlay preview is **NOT RUN**, and its acceptance gate is explicitly deferred. Do not add a transport/proxy framework in this release, relax the guard, or describe local UI tests as hosted candidate preview.

The observed active RC2 hosted evidence remains four roles / 40 views. The financial-review service lookup 403 is an actual finding on that active release; its local permission-gating correction passes local checks but is not yet hosted-verified. Preserve that distinction in the final handoff. Shared demo-role accounts and the already-approved demo password remain valid for the limited customer demo; no new personal-account or ceremonial owner prerequisite is introduced.

### Remaining finite verification sequence

1. Complete the running final independent cache-scope review, full Vitest and ESLint. Resolve actual findings in their current bounded scope; if source changes, rerun affected checks and reconcile final-source evidence. Complete formatting/diff checks. Do not rerun already-passing unrelated native suites absent changed native source or a new failure.
2. Freeze the accepted source and produce one immutable **`20261110-review-desk-rc1`** with the established release builder. Build all three apps and the Linux binary; retain source fingerprint, generated-assets manifest and source archive hashes. Treat an existing chunk-size advisory as a recorded warning, not a hidden failure or reason to redesign bundles.
3. Verify exact candidate payload/archive safety, extracted-source build where established, hash/inventory consistency and candidate-specific bounded Linux smoke. Smoke should distinguish process/SPA health from database-dependent API readiness; an expected unavailable-dependency 503 is not full application acceptance. Capture clean shutdown and dispose only owned temporary resources.
4. Stage once through the existing authorized SFTP procedure with prior-candidate rollback preservation and complete readback hash verification. No source edits while building or packaging. If a post-build source correction is required, issue a new immutable candidate rather than overwrite this version.
5. Recheck current public health/readiness/active asset identity after staging as continuity evidence. With no remote restart capability, do not claim the staged candidate is active. An operator restart and observation of the new served asset hashes are the exact remaining deployment step; after that, recheck the previously failing financial route and changed list pages on the actual candidate.
6. Close documentation with actual candidate paths/hashes, current active versus staged versions, corrected findings, real test scopes/counts and failures/retries, pending activation and the preview NOT RUN limitation. Record actual work timing, not an assumed full three hours. Preserve historical receipts and avoid invented complete-roadmap/security/UAT claims.

### Explicit remaining gates and residuals

- **Operator activation and affected hosted UI acceptance:** pending; local fixes are not active-site evidence.
- **Static-overlay candidate preview:** NOT RUN because the strict redirect guarantee could not be met; no impact on valid local browser/build evidence.
- **Health retained October 30 scheduler gate:** NOT VERIFIED due to absent historical successful job; no later fabricated run or replacement payment.
- **Reconciliation-history continuation and broader untouched lists:** recorded product residuals, deliberately outside this candidate.
- **S3 canonical signed-URL inference:** open/profile-specific; local logical-byte routing does not prove the S3 residual closed.
- **Whole-system log/privacy certification, full capacity, recovery, fiscal/ERP/import source integrations and formal UAT:** remain their separately documented scopes/inputs. Accepted finite packages do not imply these are complete.

Finish the sequence above. No new feature, broad audit, monitoring infrastructure or account-policy expansion is needed to complete this window's release work.

## Final bounded regression selection — approximately 01:40 UTC

Root reports immutable RC2 built and archive/extracted-source/Linux lifecycle verification passed. RC1's invocation failed on native stderr warning handling and is retained as a failed attempt; do not overwrite it or call the sequence first-pass green. Full Vitest remains in progress. One finite additional **local mock-only** browser set is justified by the combined shared formatter, read-context cache and payer list changes:

| Existing spec | Purpose |
|---|---|
| `tests/e2e/onboarding.spec.ts` | Administrator lookup and financial reviewer batch-result → invoice decision → totals → finalization tour; verifies O11 retains tour targets and mutation invalidation updates the mock view. |
| `tests/e2e/provider-onboarding.spec.ts` | Mobile keyboard navigation and clinical eligibility tour; shared Help replay/deep-link behavior through its `onboardingChecks` registration. |
| `tests/e2e/member-onboarding.spec.ts` | Phone-first reimbursement progression and receipt-scan gating within mock state; shared Help replay and deep-link behavior. |
| `tests/e2e/provider-help-guidance.spec.ts` | Empty eligible-source Help remains usable and does not create a draft. |
| `tests/e2e/provider-billing-guidance.spec.ts` | Local-day date defaults, selected claim versus period meaning, invoice filter/back/mobile navigation. |
| `tests/e2e/member-reimbursement-guidance.spec.ts` | Requested versus approved display and next-step guidance without submission. |

Use existing `tests/e2e/playwright.config.ts` projects and exact file list, one worker. List discovered tests first because the onboarding helper registers additional cases; report the actual discovered/executed count, not a guessed six-file count. Explicitly set `E2E_REAL_API=0`, clear existing hosted/API-target variables for this process, and verify the three loopback test servers on 5199/5198/5197 are owned mock-enabled servers. Do not reuse an unknown listener; do not change global environment or stop another process. The mock suites may perform synthetic commands inside the browser mock only; never point them at durable/local real or hosted APIs. If existing safe test servers cannot be verified, stop this optional run rather than repurpose the production/demo stack.

Do not add the older broad `m7.spec.ts`/`provider-billing.spec.ts` export/write journeys or capture-only suites merely to increase test count. The selected modern financial onboarding already tests the relevant decision/invalidation path. No durable record, actual upload/scan, payment or institution acceptance is established by mocks.

**Stop criteria:** one clean selected run completes the remaining local cross-app onboarding/financial regression evidence. On failure, classify stale selector/fixture versus actual regression; perform one bounded diagnostic/fix cycle only if warranted. If product source changes, invalidate the candidate and build a new immutable version. If only a test/harness change occurs, reconcile source fingerprint/package contents explicitly; do not silently claim the frozen archive includes that change. Do not keep broadening suites after the selected run passes.

There is no additional unimplemented roadmap milestone that can honestly be closed by these checks alone. They support the local PC-03/PC-05/PC-06 cross-app regression obligation and the accepted finite overnight packets. Formal UAT, retained calendar proof, external integration, capacity/recovery and activation remain their stated separate evidence scopes. Once this selected regression and current release gates pass, proceed to final staging/readback/documentation handoff; no further implementation or waiting to fill the window is recommended.

**Latest gate result supplied by root:** full Vitest finished **1284/1287 passed, three failed, zero skipped**. Failures are the lodging mock date/cancellation assertion (`m6.test.ts` around line 1282), a multi-tenant flow expecting the home heading, and TenantSettingsPage's duplicate Management heading selection. Independent diagnosis is underway; do not assume all three are stale tests before evidence. No upload has occurred. RC2 remains its frozen built baseline; required corrections will use **RC3** with fresh source/package verification and affected reruns. Retain this failed full-run result even after correction passes. The final six-spec mock regression can proceed independently on the controlled mock target, with source changes serialized before any new candidate freeze.

## Final closeout — 2026-11-10 approximately 01:57 UTC

**Finite selected overnight work is complete locally and staged; operator activation remains pending.** This conclusion supersedes prospective/in-progress wording above while retaining historical failures and their timing. Root's actual closeout receipt is `tmp/bioindex-deployment/review-desk-closeout.json`; detailed native/privacy/load scopes remain in their individual reports. Astra records the integrator's evidence here rather than claiming an independent rerun.

- **Final candidate:** `20261110-review-desk-rc3`, staged at **01:56:47 UTC** with readback verification and rollback preservation. RC1's invocation warning failure and RC2's earlier frozen build remain historical candidates; neither is substituted for RC3 evidence.
- **Final frontend:** **172 files, 1287/1287 tests passed, zero skipped**. The earlier 1284/1287 run remains recorded. Its three failures were resolved by test-only date/fixture and heading-selection corrections; they were not hidden or mislabeled as an initial all-green run.
- **Browser/static:** local integrated browser 3/3 and selected mock-only regression 16/16 passed; all eight workspace typechecks, ESLint and formatting passed. These establish local/mock behavior, not hosted candidate acceptance.
- **Package/runtime:** final source archive rebuild, static ELF checks and candidate-specific Linux lifecycle passed; health response measured **0.228 seconds**, SIGTERM shutdown **0.007 seconds**. Exact inventory/source/binary/archive fingerprints belong to the closeout receipt. No database schema/query change or environment-setting change was made.
- **Privacy/load packets:** accepted bounded native/independent evidence is retained in the operational/clinical disclosure and load reports. No claim of full security, full-capacity or live external-provider acceptance is added.
- **Actual active host:** the **01:56:57 UTC** post-staging health/readiness/three-app asset-hash check still identifies **`20261109-demo-usability-rc2`**, with **`restartRequired: true`**. New RC3 is staged, not active. The earlier financial-role 403 finding belongs to the still-active release; its correction is locally verified only.
- **Candidate overlay preview:** **NOT RUN**, for the redirect-boundary limitation already documented. No preview acceptance is inferred from local browser or package checks.

O1/O6/O7's selected diagnostic boundaries, O2's bounded isolated load-harness corrections/evidence, O4's current-state reconciliation, O8/O9/O11's payer-list reachability/recovery, O10's count meaning and O12's exact decimal display are the selected completed local deliverables. O3 completed as a truthful retrospective assessment with the retained health gate **NOT VERIFIED**, not a successful scheduler acceptance. O5 supplied actual active-release role evidence and a reproduced locally repaired finding; its final new-candidate hosted check remains pending. These finite outcomes do not close all of M10 or all roadmap work.

**Exact next external step:** an operator restarts the panel application, after which the served asset hashes must identify RC3 and the actual candidate's financial reviewer route and changed lists must be rechecked. Until then preserve the active-versus-staged distinction. No further feature scope, repeated checks or waiting is required for this selected plan's local/staging completion.

Work began **00:23:16 UTC** and closeout is approximately **01:57 UTC**—about **1 hour 34 minutes**, not three hours elapsed. The user authorized work through 03:23:16 UTC; completion of this finite selected scope ahead of that deadline is recorded without padding or a false duration claim. Luna owns the broader roadmap/runbook/morning-report reconciliation; this final planning update changes only this document.
