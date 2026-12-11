# Synthetic matching and local response clock UI receipt — 2026-11-12

The matching exercise has typed API operations, a compact provider/scenario list, and a document group detail. The operator downloads fixed XML, uploads/scans/imports through the existing fiscal inbox, selects a CLEAN source, and explicitly adds each sequence with an ETag and idempotency key. The group locks only when all sources are present; run/resume uses the current cohort version. Reload recovers `latestRunId`, and filtered trace pages link to currently readable inbox items. Partial counts remain provisional and no count is presented as accuracy. The UI never writes an invoice, claim, allocation or payable.

The response panel now shows the fixed 192-hour local test timeline with distinct wall UTC and mailbox effective time. Submission, approval and delivery retry close when virtual time reaches the test deadline. The mailbox has a collapsed clock section with explicit reminder/deadline steps; a read-only checker can view it without advancing. Response source hashes, actor IDs, reason codes and attempt codes remain available under **Technical record details** while the main view shows the decision, human reason and actor roles.

## Verification boundary

- Focused Vitest: **4 matching**, **27 fiscal response/inbox**, **13 mailbox** tests passed. These use mocked typed operations and exercise ETags, explicit actions, permission loss, source and context guards, virtual deadline and checker read-only behavior.
- Isolated Chromium Playwright: **7 fiscal UI cases passed** across inbox, mailbox and matching specs. The four-source matching case explicitly adds four CLEAN fixture-backed selections, locks, runs, filters results, and checks sequential ETags/request keys. Browser fixtures do not stand in for actual scanning or the native 1,000-source acceptance.
- Backoffice typecheck and scoped ESLint: **passed** after final copy changes.
- The root/backend agents own real authenticated API/native 1,000-source and financial before/after fingerprint receipts.

Stable screenshots: `tmp/full-acceptance-20261110/fiscal-final-ui/synthetic-match-complete-{desktop,phone}.png`, `synthetic-response-pending-{desktop,phone}.png`, and `mock-mailbox-imported-{top,scrolled}-viewport.png`. The phone viewport assertions place the sticky header at y=0 at top and after scrolling; the apparent mid-page header in stitched full-page screenshots is a capture artifact.
