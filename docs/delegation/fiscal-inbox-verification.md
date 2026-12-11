# Fiscal review inbox verification

## Scope

Local inbox imports bounded UBL Invoice XML as `PARSED_UNVERIFIED` evidence, displays current document-disclosable rows, and associates an existing draft manual invoice. It does not validate signatures or schemas, issue fiscal documents, or change invoice amounts, approvals, allocations, or payments.

## Receipts

- `KAPSORA_TEST_ADMIN_DATABASE_URL=postgres://postgres@127.0.0.1:56432/postgres?sslmode=disable GOTOOLCHAIN=go1.27.4 go test ./internal/fiscal/application -count=1 -v` passed `TestFiscalMigrationBackfillsOnlyIntactSystemFinanceRole` and `TestReviewInboxImportAssociationAndDisclosure` on 2026-11-11. Disposable databases were migrated from 88 to 89 and from zero through 89 respectively.
- `go test ./internal/fiscal/...` passed application, intake, and HTTP transport packages. HTTP tests cover duplicate and unknown JSON fields, malformed bodies, strict If-Match syntax, and generic authority/conflict problem mapping.
- `go test ./internal/fiscal/... ./internal/app/api/...` passed after runtime service composition and route registration in `internal/app/api/main.go`.
- Native cases cover import idempotence, provider-owned source requirement, wrong-provider invoice refusal, stale inbox and old-invoice versions, replacement and unlink events, retained invoice protection after unlink, current source disclosure on list/detail, exact source decimals beyond six fractional digits, and narrow system-role upgrade.
- The native application case uses the PostgreSQL audit recorder and verifies five committed `audit.event` rows for two imports, link, replacement, and unlink. It also checks that replay access passes with current authority and fails when the source disclosure or import grant is revoked.
- Identical XML uploaded as a second logical document returns the original inbox row and source without another audit event. Native cases independently revoke disclosure to the submitted alias and retained original before import and stored-result replay, and reject an unowned source.

## Limits

The native application test uses a source test double that queries inside the transaction. Document module tests separately exercise byte integrity, canonical source and current disclosure checks. End-to-end API routing and browser flow are verified by the integration owner.

## Backoffice review UI

- `pnpm -r typecheck` passed across the web workspace. Scoped ESLint and Prettier checks passed for the fiscal pages, API wrapper, routing, help, locales, and browser test.
- `pnpm exec vitest run web/apps/backoffice/src/fiscal/FiscalInboxFlow.test.tsx web/apps/backoffice/src/help.test.ts web/apps/backoffice/src/tour.test.ts web/apps/backoffice/src/billing/BillingAccess.test.tsx web/apps/backoffice/src/pages/HomePage.test.tsx` passed 37 tests. Fiscal cases cover clean-source import, exact decimal comparison, link and unlink history, read-only and 403 states, 412 reload, and direct upload that remains unavailable for import while PENDING or after INFECTED.
- `pnpm exec playwright test --config tests/e2e/playwright.config.ts tests/e2e/fiscal-inbox.spec.ts --project chromium` passed. The browser check covers keyboard opening and closing of the compact import form, the right-side Help drawer and Escape, desktop and 390 px layouts, and horizontal overflow. Screenshots are in `test-results/fiscal-inbox-fiscal-inbox--53cbd-at-desktop-and-phone-widths-chromium/`.
- The UI keeps the parsed-unverified notice on list and detail, waits for a CLEAN uploaded XML, caps automatic scan polling at two minutes with manual refresh, and compares existing DRAFT MANUAL invoice fields before association. Import and association permissions hide unavailable controls; server errors remain authoritative.

The Playwright run uses synthetic browser responses for fiscal records and is a layout and interaction receipt, not proof of the live fiscal API. The integration owner verifies the real HTTP lifecycle separately.

## Integrated HTTP and release gates (root)

`tmp/full-acceptance-20261110/project-fiscal-final-native.log` passed 9 top-level / 19 including subtests, zero failures or skips, with Go 1.27.4 and isolated PostgreSQL at 127.0.0.1:56432. It covers the real authenticated API, migration 88?89 and one-owner startup, fiscal persistence/transport and document bridge. The intake package had no matching tests in this filtered run; its parser and role-template regressions passed separately in `project-fiscal-roles-parser.log`.

The final real HTTP lifecycle was rerun after safe duplicate-upload support (`project-fiscal-upload-dedupe-http.log`, exit 0). It uses real sessions, CSRF, the production router, a temporary Local object store and a deterministic test scanner. It uploads bytes, completes/scans/imports, reuploads identical XML and replays both receipts, creates an existing manual invoice, links/unlinks and reloads history. Invoice status, amount and version stay unchanged; exactly three business audit events are recorded. Removing document.read or retained invoice.read hides list/detail and refuses both saved receipts. Anonymous, ungranted, other-tenant and revoked actors are refused. This is not a live antivirus or hosted browser receipt.

All maintained Go packages passed patched-compiler lint (`project-go1274-lint-r3.log`, 0 issues); the final affected-scope repeat after duplicate handling also passed (`project-fiscal-final-lint.log`). The final Go 1.27.4 vulnerability scan (`project-final-go1274-vulnerability.log`) has zero reachable-symbol findings and ten module-only findings, which remain recorded. Hosted activation is pending the separately verified deployment package and restart.
