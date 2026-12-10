# O11 payer batch review list continuation

Date: 2026-11-10. Status: source and focused tests complete; independent review and root's local narrow/wide browser acceptance pending.

## Bounded change

- `web/apps/backoffice/src/billing/BatchReviewListPage.tsx` now takes validated status/cursor from the URL, follows server `nextCursor`, preserves browser history and detail return, and offers first/previous navigation for a direct cursor. The existing Submitted/Under review shortcuts, `batch-result` and meaningful `batch-empty` tour anchors, responsive cards/table, and server-provided submitted total remain.
- A page containing only provider DRAFT records keeps its next-page control. DRAFT records are hidden from the payer list. Empty first, filtered and later-page messages distinguish those states.
- Retryable read failure keeps known rows only within the exact directory read context and status; 401/403 responses and loss of `invoice.read` hide them. `batch.review` changes review versus view guidance and does not gate the read.
- `web/apps/backoffice/src/billing/listSearch.ts` adds only `BATCH_REVIEW_STATUSES` and `billingBatchListSearch` to the O9 helper. `web/apps/backoffice/src/billing/queries.ts::useBatches` adds an optional `enabled` flag, retaining its `['billing', tenantId, 'batches', ...]` invalidation prefix and 100-record server page size. Root wired the route to `billingBatchListSearch` and kept the existing `invoice.read` route gate.
- Adjacent regression file: `web/apps/backoffice/src/billing/BatchReviewListPage.test.tsx`.

## Verification

- New O11 adjacent suite: **8/8 passed**. It covers the 100-DRAFT first page with a later submitted row, URL/history/deep cursor, read-only `invoice.read`, retry and retained rows, filtered terminal page, 403, permission loss, and actor/status scope changes.
- Combined O11 adjacent, existing batch lifecycle and billing access suites: **38/38 passed**. This includes the same eight O11 tests and is not an additional 38 tests.
- Backoffice TypeScript check, targeted ESLint, Prettier and `git diff --check` passed.

No payment, invoice, batch review or other business command was issued by this implementation. Local narrow/wide browser acceptance and independent review remain with root. This report makes no hosted or deployment claim.
