# Fiscal signature and synthetic response UI receipt — 2026-11-12

## Scope

- The inbox detail now reads current signature evidence and offers an explicit signature check under `fiscal.signature.verify`. It reports integrity, test signer policy, and unchecked revocation separately. The synthetic fixed-time policy, source hash, policy and fixture hashes remain visible. Fixture download is offered only to import/upload-capable users and feeds the ordinary document flow.
- The separate synthetic response panel reads commercial mailbox eligibility, creates/edits a reasoned draft, submits it, exposes approval/return only to the separate checker grant, supports explicit delivery retry, and shows status, safe receipt, and history. Commands carry ETags and retained request keys. Source/hash/context/permission errors hide stale data. The panel states that it does not send a real fiscal response or change invoice decisions or money.
- The mailbox page now presents human run/example/entry labels and moves raw provider and fixture identifiers into technical details.

## Verification

- `pnpm exec vitest run src/fiscal/FiscalInboxFlow.test.tsx`: **26 passed**. Mocked operations cover signature read/check, read-only reviewer, source mismatch, late inbox callback, response maker creation/submission, checker self-approval disabled, and permission loss.
- `pnpm exec vitest run src/fiscal/MockMailboxFlow.test.tsx`: **11 passed**.
- `pnpm exec playwright test --config tests/e2e/playwright.config.ts tests/e2e/fiscal-inbox.spec.ts --project chromium`: **5 passed** using isolated browser fetch fixtures. The commercial case creates and submits a reasoned response deliberately. This is browser UI proof, not real API acceptance.
- `pnpm exec playwright test --config tests/e2e/playwright.config.ts tests/e2e/fiscal-mock-mailbox.spec.ts --project chromium`: **1 passed** using an isolated browser fetch fixture.
- Backoffice typecheck and scoped ESLint: **passed**.

The mailbox full-page phone screenshot placed its sticky app header partway down the stitched page. Viewport captures at scroll top and page bottom, with `header.getBoundingClientRect().y === 0` assertions at both positions, show the header correctly at the top with no horizontal overflow. The affected full-page image is a screenshot stitching artifact.

Stable desktop/phone browser screenshots are in `tmp/full-acceptance-20261110/fiscal-final-ui/`: `synthetic-response-pending-{desktop,phone}.png` and `mock-mailbox-imported-{top,scrolled}-viewport.png`. Backend/router, worker, database, and real API acceptance are owned by the root/backend agents.
