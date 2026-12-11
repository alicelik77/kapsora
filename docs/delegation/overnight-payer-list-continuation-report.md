# Overnight payer list continuation — 10 November 2026

Status: **O8 accepted; O9 and O11 source review passed.** These are local UI changes. No hosted deployment or durable business write is claimed.

## O8 — Backoffice claims

`ClaimListPage` exposes the server cursor with URL-backed Next/Previous controls, all 14 contract statuses, clear status changes, a distinguishable later-page empty state, and narrow cards. A direct cursor without an in-memory trail offers **First page**. Browser history restores the filter and cursor after opening a detail. The list query key retains the claim-list mutation invalidation prefix and includes `directoryContextKey`, which covers actor, tenant, session, permissions, and scopes.

Failed first reads and later-page reads offer Retry. A transient failed read may show labeled rows from the last successfully loaded page only within the same authorization context and status. A 401/403 or loss of `claim.read` hides cached and retained rows and navigation immediately; permission loss disables list reads. A same-actor scope change creates a fresh list query and hides old rows while that read is pending. Person and organization name lookups remain permission-gated.

The root reported O8 acceptance, typecheck/lint/format checks, and a local mocked desktop/mobile/detail-return browser check. The final focused test rerun is counted below.

## O9 — Settlement and reimbursement desks

Both list pages read validated URL status/cursor values, expose continuation and retry, and retain a transiently failed page only within its authorization context and status. Their query keys include `directoryContextKey` after the existing mutation invalidation prefixes. A same-actor scope change hides old rows and starts a new read. A denied read hides cached rows; the `BillingAccess` boundary unmounts a list when its grant is lost. A direct cursor offers **First page**. Settlement payable/paid and reimbursement requested/approved columns use the same server fields and shared formatter.

The reimbursement list hides DRAFT rows. If a server page contains only drafts and has a next cursor, it says no submitted reimbursements appear **on this page** and still offers Next. It does not infer that the full list is empty from visible rows.

## O11 — Batch review desk

The batch list exposes a validated status and cursor URL, Next/Previous with browser history, retry, and narrow cards. It reads up to 100 API rows per page. Provider DRAFT rows remain hidden from the payer review list; a DRAFT-only page still offers Next when the server returns a continuation cursor. An `invoice.read` viewer can open a batch without `batch.review` commands. A forbidden read or loss of `invoice.read` hides loaded and retained rows. Query keys and retained rows use `directoryContextKey`; the batch mutation invalidation prefix remains `['billing', tenantId, 'batches']`. A direct cursor with no known trail offers **First page**.

## Verification and count boundaries

Independent source review found no blocker in O8/O9 scope changes or O11 continuation and grant handling. The three focused list test files (`ClaimListPage.test.tsx`, `BillingListContinuation.test.tsx`, `BatchReviewListPage.test.tsx`) passed **28/28** in one rerun. This includes three same-actor scope-loss regressions for claims, settlements, and reimbursements, and eight batch-list cases. The runner emitted jsdom `window.scrollTo` notices; exit status was zero. O11 same-actor scope behavior is supported by the shared context key and page/query scopes, without a dedicated scope-loss case in its test file.

Earlier **18/18 O8** and **23/23 O9 plus BillingAccess** figures were separate point-in-time runs and overlap these test files; they are not additive evidence. The root reported final local browser checks **3/3** for desktop/phone record lists and the actual exported money formatter, and workspace typechecks passed. These checks are local, not a hosted deployment.

## Separate formatter correction

The root reproduced a preexisting cent-loss bug in shared `@kapsora/i18n` `formatMoney` for valid database-range decimal strings. O12 separately corrected that formatter and added exact large-amount list fixtures, shared formatter tests, and an actual-export Chromium check. This is a separate shared-package change, not part of the O8/O9/O11 list logic; its independent review and broad acceptance remain with the root.
