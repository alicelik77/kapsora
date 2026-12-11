# Roadmap continuation — 10 November 2026

Planning owner: **gpt-6-astra**. The user's new instruction, **“durmadan kalan işleri de bitir”**, supersedes the prior finite packet's self-imposed stop. Continue independent, useful remaining work and acceptance; do not manufacture a milestone, alter historical calendar evidence or wait behind an external gate that does not block local work. No new fixed deadline is inferred here.

The preceding overnight plan and closeout remain historical evidence. Root reports **04:08:04 UTC** health OK, readiness ready and all three live asset hashes matching **`20261110-review-desk-rc3`**, `restartRequired: false`. The operator has activated that candidate. Activation is no longer a blocker; root is now executing actual hosted financial read-only acceptance. Do not repeat the old restart-pending message or confuse this with acceptance of subsequent C1/C2 changes.

## Final status update — 2026-11-10

C1–C6 passed their bounded local acceptance and are included in candidate `20261110-continuation-rc1`. Root built and verified the package from a stable 1,946-file source fingerprint; the Linux amd64 binary, source archive, source-root rebuild, Linux smoke and full SFTP readback passed, with the RC3 rollback copy preserved. The user restarted through CelikPanel. At **07:10:21 UTC**, the live check showed RC1 active, health/readiness `ok`/`ready`, all three app assets matched and `restartRequired: false`. The new actual-host read-only acceptance passed **5 roles/58 views**. It verifies observed read paths, not file delivery, business writes, or full institutional acceptance. No database, environment, public directory or business records were changed by staging or restart. See [combined closeout receipt](../../tmp/bioindex-deployment/continuation-closeout.json), [current activation check](../../tmp/bioindex-deployment/continuation-staging-live-check.json), and [RC1 hosted acceptance](../../tmp/bioindex-deployment/continuation-activated-acceptance.json). This status update records outcomes only; it does not replace or expand the approved plan.

## Current assigned parallel work

Two explicit **gpt-6-sol** streams are assigned: `/root/reconciliation_c1_0410` and `/root/report_disclosure_c2_0410`. Root owns router integration, native test serialization, hosted credentials/execution and final acceptance. Luna may perform bounded recovery documentation after a slot is free. Astra owns subsequent decomposition. Preserve all dirty-tree work; no reset/clean/stash, durable business mutations, global host/service changes, production restore, credential output or unrequested remote writes.

### C1 — Reconciliation history: reachable, contextual, recoverable

**Observed gap:** `ReconciliationListPage.tsx` uses local scope/status state, discards continuation from a 100-row API page and replaces loaded content on error without retry. Its `useReconciliationRuns`/`useReconciliationRun` cache keys lack the actor/read-scope context already added to other billing lists. This is a real reporting workflow completion, not a scheduler correction.

**Owner paths:** `web/apps/backoffice/src/billing/ReconciliationListPage.tsx`, focused adjacent tests, narrowly scoped reconciliation search additions in `billing/listSearch.ts`, and reconciliation-only hooks in `billing/queries.ts`. Root alone changes `/billing/reconciliation` router validation. Preserve other accepted billing hooks and invalidation prefixes.

**Outcome:** URL-backed validated scope/status/cursor; explicit continuation and back/history behavior; safe first-read/retry/retained-page states; exact server totals; current actor/tenant/read-provenance cache isolation including same-actor scope changes. Respect actual `report.read` access; do not borrow invoice permissions or enable exports. Existing mobile cards and table remain. A stale or inaccessible page cannot retain data after permission/context loss. Filtering changes reset cursor and invalidate retained content; only retryable errors retain known same-context rows. Detail navigation and browser back preserve the chosen period/history context that the current API supports.

**Acceptance:** mocked >100 rows reach page two; status and TENANT/PROVIDER scope changes update URL/reset cursor; back/forward and detail-return work; failed continuation recovers without losing usable same-context records; same-actor grant-scope change and revocation clear cached/retained rows; financial decimal strings remain untouched; no scheduler command/export/write request. Focused tests, typecheck/lint, independent review and one bounded local narrow/wide browser flow. A failed historical October job remains NOT VERIFIED regardless of a better list.

### C2 — Reporting/export diagnostic disclosure boundary

**Observed gap:** `internal/report/transport/http/handler.go` still logs raw fallback error values while claiming errors cannot contain identifiers/clinical text. `application/export.go` logs raw render errors, and `expiry.go`/`reconcile.go` log raw tenant errors. Export failure persistence appears to use `failureCodeFor` rather than free-form text; verify that chain instead of assuming every failure field leaks.

**Owner paths:** report HTTP handler/tests and the three named application files with focused tests as needed. No overlap with C1 web files. Trace actual wrapped database/object-store/render errors through production failure paths with synthetic sentinels. Correct confirmed log/response disclosure using fixed safe code/type/context; preserve allowed IDs, export kind, period and correlation. Do not copy raw errors under a renamed field, suppress fixed failure codes or change retry/FAILED/expiry semantics.

**Acceptance:** synthetic marker absent from HTTP logs/response and export/reconciliation/expiry failure logs; expected 403/404/409/500 mappings and safe failure codes remain; normal export completion/failure and per-tenant continuation behavior pass focused isolated tests. Independent review verifies final source and records unreviewed modules explicitly. No actual hosted export, log scraping, historical-row scrub or “all security complete” claim.

## Parallel root acceptance

Use the now-active RC3 for a bounded actual-host financial reviewer journey that previously returned the unauthorized service lookup 403. Verify that request is no longer sent without its permission, permitted batch/claim/list reads work, and existing financial/clinical separation remains. Retain the business-write guard and rate-limit pacing. Record exact active hashes, route/result and inspected viewport; do not rerun ten accounts simply to inflate evidence. This closes the prior RC3 activation/affected-read gate if it passes, not C1/C2 hosted acceptance.

## Next sequence after C1/C2 — meaningful recovery work

### C3 — Correct the recovery contract and separate rehearsal from production (Luna bounded docs, Sol review)

There is a concrete unresolved documentation defect: `docs/runbooks/backup-restore.md` says RPO 15 minutes/RTO 4 hours attributed to baseline §31, while the frozen baseline at lines 2405–2406 specifies **RPO ≤5 minutes and DR RTO ≤2 hours**. `WP-I10-03-operations-recovery.md` explicitly identifies this discrepancy. Correct the runbook against the repository baseline; no web/tool-version upgrade is necessary for this correction.

The runbook also presents in-place service-stop/restore commands. Add an unambiguous isolated-drill path and scope boundaries: named source snapshot, separate restore database/data directory and object-storage copy, encryption-key dependencies without values, worker/scheduler disabled until target verification, measured checkpoint/restore timestamps, and explicit source preservation. Keep genuine operator production recovery instructions separately labeled; do not execute them. Distinguish CelikPanel local file storage from S3/versioning assumptions, and link to the actual deployment profile rather than insisting every deployment uses six systemd units.

**Paths:** `docs/runbooks/backup-restore.md`, corresponding bounded status in `WP-I10-03-operations-recovery.md` after review. Root supplies current deployment facts; do not invent a backup schedule or claim a drill occurred. Acceptance is corrected normative targets, source-safe rehearsal instructions, actual profile distinctions and independent review. This completes a documentation prerequisite, not the owner-deferred full DR milestone.

### C4 — Disposable recovery rehearsal of a synthetic local profile (Sol, after C3 contract review)

Root first checks available **existing project-owned** isolated PostgreSQL tooling and temporary-directory support; no installation, root/system settings, durable database dump or real key inventory. Build a finite harness around a fresh synthetic disposable source database and temporary local object-store directories. Use the existing application schema/fixture tooling only in that owned target. The restored target must be a different verified path/database, never the source; both are disposable. Do not run the production runbook commands.

Rehearse a recoverable application checkpoint: synthetic tenant/person identifiers and encrypted-field roundtrip using a newly generated test-only key, secure/quarantine file separation and hashes, logical document references including a synthetic dedup alias, and selected exact ledger/balance/reference invariants available in the fixture. Dump/restore with existing native tools to the separate target, restore the synthetic file copy, and verify the checkpoint through scoped repository/application reads. Do not start outbound jobs, deliver email, reconcile payments, run an external dependency or create production records. Missing required test tooling yields a precise preparation result, not a false restore PASS.

**Contract before implementation:** root/Sol records exactly which tables/files, snapshot consistency point, restore commands, test-only key handling and cleanup ownership are included. Do not promise PITR or zero-loss concurrent consistency from an offline logical dump. Restore verification must detect a deliberately missing/corrupt file or wrong test key in disposable negative controls rather than merely report that `pg_restore` exited zero. Ensure source remains unchanged, destination paths cannot resolve outside the owned workspace, and both owned fixtures are cleaned after evidence capture.

**Acceptance:** actual backup/restore timestamps, artifact hashes and elapsed time; source/destination separation; exact restored synthetic invariants; clean/quarantine and reference checks; wrong-key/missing-file negative results; owned cleanup. Report **synthetic local-profile restore rehearsal**, not production RPO/RTO, PITR, external storage recovery or M10 DR completion. The owner-deferred Ubuntu/systemd/full DR execution remains separate, but does not block this reversible local harness/verification if root selects it under the user's continuation.

### C5 — Authenticated local document-byte boundary proof (alternate next Sol packet)

If C4 requires unavailable tooling or its safe fixture contract cannot be kept bounded, close the actual current-profile document evidence gap instead. Existing `internal/document/application/local_bytes_test.go` covers one INTERNAL upload/scan/read, cross-tenant and manually removed read permission; it does not itself prove the actual HTTP `/documents/{id}/bytes` route with member ownership, health-report/invoice projections, session/grant revocation or export expiry. Inventory existing API tests first to avoid duplicating proof already present.

Use existing isolated native fixtures and temporary LocalStore, fake scanner clearly labeled, and the authenticated router. Select a small exact matrix: valid own logical document; other person/tenant denied before bytes; permission/session loss after URL issuance; unclean/purged bytes denied; one health/report or invoice authority-sensitive attachment using existing fixtures. Assert byte hash/content length for success and no body bytes/store-open on refusal. Preserve reasons/audit behavior and security headers. Test-only additions are enough unless a real defect is reproduced. No S3 transport redesign or hosted upload is authorized by this packet.

This proof makes the deployed local-storage profile's boundaries reviewable while leaving the distinct S3 canonical-key inference residual explicit. It does not erase or accept that S3 risk. Any production correction requires its own bounded review and relevant reruns.

## Externally dependent work remains explicit

- The retained October 30 health scheduler window has no successful job; do not manufacture a later pass or rewrite due dates.
- Full capacity needs a designated target/data/session model; the accepted 15-check smoke is functional evidence. Do not load bioindex.net.
- HR/source/vendor/ERP/fiscal integration semantics and institutional UAT require their actual inputs; do not invent adapters or signatures.
- Full production recovery, PITR and external-provider restoration need designated operational environments; a synthetic rehearsal is useful independent evidence, not substitution.
- S3 signed-URL inference requires a separately reviewed delivery/storage contract; current local logical-byte routes do not close the S3 issue.

## Integration and progress rules

Accept each coherent packet on final-source tests and independent review, then advance to the next useful unblocked packet. Do not repeatedly package each minor change: root chooses a consolidated source freeze after accepted C1/C2 and any selected C3–C5 work. Build/archive/Linux/hash/readback evidence belongs to the exact new immutable candidate. Active RC3 stays the known deployed version until later actual asset evidence proves otherwise. Preserve failed attempts and distinguish mocked, native isolated, hosted read-only and operator evidence.

Initial state: C1/C2 assigned; root hosted RC3 financial acceptance pending; C3–C5 planned conditional sequence, not completed work. Astra made no product/test/runtime changes in this planning pass.

## Follow-up evidence and C5 selection

Root reports actual hosted RC3 acceptance now passed **five roles / 54 views**, without unexpected errors or business writes. This closes the prior RC3 activation and affected hosted read-only gate; it does not verify unshipped continuation changes. C1 independently passed eight new / sixteen combined tests plus typecheck/lint, with narrow/wide browser proof in progress. C2's logging-only delta and strengthened positive-control markers passed independent review and three native scopes. C3 corrected the normative recovery targets/profile guidance. C4's contract is approved and existing native PostgreSQL 18 dump/restore tools are available; its bounded private DB/local-store rehearsal is being implemented.

**Astra decision:** C5 is useful **after C4**, not merely a fallback. Recovery consistency and HTTP authority are different acceptance questions. Source inventory across `internal/app/api` and `internal/document` tests found `/bytes`/`OpenLocalBytes` only in the single application `local_bytes_test.go` case. Existing API ownership/attachment/export suites use POST `/download` with `objectstore.Memory` and presign counters. They do not exercise the local GET/PUT byte transport through the authenticated router. Do not duplicate their entire existing authority matrices; test the transport composition they leave unproved.

### C5 exact implementation/acceptance packet (Sol)

**Ownership:** a new focused `internal/app/api/local_document_bytes_authority_test.go` and narrowly scoped test helpers beside existing document-authority fixtures; reuse the authenticated pilot/session machinery. The document application/transport production files are initially read-only. Reserve any actual production repair with root after reproduction. Do not modify C4's harness or run its database tests concurrently; fixture implementation can proceed while C4 runs, execution waits for root's private-DB scheduling.

Construct a temporary real `objectstore.Local` wrapped with an `Open` call counter, configure the document service's Local storage flag, and wire it into the actual router with real test sessions/app/tenant headers. Existing test-only fixtures may establish CLEAN state where scanner behavior is not under test; label this honestly. Prefer reuse of the existing full upload/scan application proof to keep this new matrix finite. Do not call direct application methods as the final authority assertion.

Required matrix:

1. Authorized member obtains a logical `/documents/{id}/bytes` route through the existing download operation and GETs exact bytes/hash. Assert no canonical storage key, another document ID or filesystem path in the returned route. Verify `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, correct content type and attachment disposition. Assert actual response byte length; do not require a Content-Length header the streaming contract does not promise.
2. A different person in the same tenant, another tenant, and unauthenticated session cannot read those bytes; `Open` counter is unchanged on each refusal. Preserve established 401/403/404 semantics rather than inventing one universal status.
3. Issue a valid route, then revoke the relevant effective grant and separately invalidate the session in the disposable DB. GET must reauthorize and refuse without opening storage. This tests actual middleware/current authority, unlike manually clearing a RequestContext map.
4. Unscanned/infected-or-purged objects cannot deliver content even when the logical route is known. Use representative states already covered by `Download`; do not reproduce every old document state test. No storage Open on refusal.
5. One parent-sensitive attachment path (report or invoice, whichever existing fixture composes cleanly) preserves its current parent read permission/projection after route issuance. For a health-report case include missing/valid access purpose only if that fixture's contract requires it; GET must not bypass the existing document/parent gate merely because POST `/download` once succeeded.
6. A Range request follows current 416 behavior without leaking bytes or opening storage. Malformed IDs stay non-disclosing. These are local transport-specific branches; do not implement range streaming in this packet.

A bounded PUT test is appropriate if the same fixture can exercise it without expanding scope: valid own pending reservation stores exact bytes, foreign/resolved-owner mismatch refuses before store write, missing/incorrect Content-Length or content type follows the current command contract. Do not claim complete upload-scanner acceptance from these transport checks; no live scanner is required.

**Acceptance:** final native tests actually run against owned isolated PostgreSQL, not skipped; synthetic success bytes/headers plus zero-open/zero-write negative controls; existing document authority/local-byte regressions remain passing; independent review verifies real router/session paths and no hidden test bypass. Record exact scope/counts and cleanup. A discovered production defect gets a bounded correction and relevant reruns, not a broad document delivery redesign. No hosted uploads, grants, files or business writes.

### Remaining independently completable work versus external gates

- C1/C2 final integrated/source acceptance and C4/C5 evidence are genuine unblocked work; continue them rather than stopping when one packet finishes.
- C3 documentation correction can be complete while the full operational DR milestone stays open. C4 proves the selected synthetic checkpoint/negative controls only; it cannot prove production PITR or an unconfigured backup schedule.
- Hosted RC3 role acceptance is now complete in its five-role read-only scope. Do not keep it marked pending or rerun it for unchanged RC3; later candidate activation/acceptance is a new release step.
- Full-capacity load, vendor/source-specific imports, fiscal/ERP and formal institutional acceptance still need their named inputs. Preparation may be concrete work, but inventing these inputs does not complete them.
- S3 canonical inference remains a real residual requiring a reviewed contract, not a reason to change the already-working local byte transport while C5 is verifying it.

After C4/C5 and accepted continuation integration, reassess actual findings and source changes for the next useful packet. Do not automatically infer completion of the entire roadmap, and do not manufacture extra tests after a finite boundary has passed without a new reason.

## Next evidence-based packet — C6 usable and context-safe export download

Root reports C1 accepted on 79/79 frontend tests, browser 2/2 and independent review; C2 accepted focused native/independent review; C3 corrected; C4 synthetic restore and actual-identity/physical-path guards passed with final delta review underway; C5 actual authenticated local-byte matrix passed two native tests in 7.24 seconds with strengthened controls and review. RC3 active hosted five-role / 54-view proof remains passed. These outcomes do not remove a separate browser-side export-download gap identified below.

### Why this packet is justified

Inspection of `web/apps/backoffice/src/billing/ExportsPage.tsx` found that local download completion is handled inside an async per-call mutation `onSuccess`: it records the watermark first, then fetches bytes and throws on a failed response, without a dedicated byte-transfer failure state/retry. Context-change handling clears only provider selection; it does not clear the open download/purpose/reason/watermark state, and its hand-built context string omits scoped grant provenance. A late URL or byte response may still open an anchor/window after a context change. These are concrete lifecycle gaps to reproduce, not a claim that every one has been demonstrated in the browser yet. Existing `m7.test.tsx` exercises the remote-URL happy path; C5 proves backend authority, not this browser completion behavior.

**User consequence:** a failed local download may appear to have succeeded or provide no useful recovery; a previous workspace's late result may act on the current workspace. This directly affects the report/export workflow and current CelikPanel local-byte profile. Prioritize it over cosmetic changes or another collection's pagination.

### C6 ownership and outcome (Sol, independent review)

Own `billing/ExportsPage.tsx`, focused new `billing/ExportDownload.test.tsx`, and `billing/queries.ts` export hooks only when necessary. Coordinate that shared file with C1 before writing. Read `directoryContextKey` and existing provider/invoice state-safety patterns; do not create a new global session framework. No backend, storage schema, authorization, signed-URL architecture, export kind or financial amount changes. Export-list continuation and unrelated period defaults are outside this packet.

First reproduce a local bytes 403/503/network failure and delayed download response across tenant/actor/same-actor scope change. Observe unhandled rejections, visible errors, click/window opening, watermark and toast—not just mutation success. Then provide an explicit operation lifecycle covering link issuance **and** local byte fetch. Snapshot the exact export/context/purpose/reason used; do not read newer draft values inside a late callback. Busy state prevents repeat actions until the complete current operation settles. Context change/unmount cancels or invalidates pending delivery and clears old dialog/error/watermark state; a late response cannot fetch/open/download, toast or overwrite a newer dialog.

For local bytes, a failed transfer gives a useful inline retry/error state without a false “opened” notice. Choose and document retry semantics: a fresh authorized download request may be required if the previous link/authority expired; do not silently reuse a stale grant or log purpose under a different context. Preserve the audited purpose requirement and existing backend validation. Blob URLs must be revoked on all relevant completion/cancellation paths and bounded cleanup, with no download click on refused/aborted data. Remote signed URLs keep existing behavior only while the initiating context is current; never claim cross-origin bytes were read/verified by the UI.

### Finite acceptance matrix

- Local successful GET: correct original tenant/app/purpose headers, expected blob bytes, one intentional download, final success notice, no premature success on link issuance.
- Local 403/503/network or blob-read failure: visible recoverable failure, no download click/opened notice/unhandled rejection; authorized retry succeeds once and clears failure.
- Delayed link response followed by tenant/actor/grant-scope change: no stale fetch/open/toast/watermark; old draft cleared.
- Delayed byte response followed by the same changes or unmount: no delivery; resources cleaned. A new export dialog/action is not closed by old completion.
- Repeated confirmation while pending: one operation, not duplicate link requests/downloads. Missing purpose remains blocked and current valid purpose/reason survives ordinary retry as designed.
- Existing remote-link happy path and responsive dialog behavior remain; member/clinical data is not introduced into new messages/logs.

Use synthetic fetch/URL/anchor spies and actual component interactions; do not create a hosted export or download real documents for proof. Run focused tests and existing export M7 coverage, backoffice typecheck/lint, and one bounded mock browser path if needed to verify actual anchor/error presentation. Independent review examines context invalidation, error propagation, resource lifetime and retained permission checks. Report exact reproduced findings and scope; no general export-system certification.

## Completion versus external inputs after C6

C1–C5 can be recorded complete only in their accepted local scopes, with C4 final delta review resolved. C6 can close a real browser workflow defect without external access. Root should consolidate the accepted continuation source into one immutable release and verify/stage it using established rollback/readback tooling; operator activation and exact deployed hashes remain separate evidence for that new candidate.

Remaining work must continue to be classified honestly: production PITR/DR and high-capacity measurement require designated targets/resources; fiscal/ERP/source-specific adapters require actual contracts; formal institutional acceptance requires the institution's result; the October scheduler absence cannot be repaired retroactively; S3 inference needs a deliberate delivery contract. These are genuine dependencies, not excuses to leave C6 or local acceptance unfinished. Conversely, do not claim those external milestones complete because recovery fixtures or smoke checks passed. No new support/personal-account ceremony is required for the existing approved demo.
