# Fiscal invoice suggestions — verification checkpoint

This is a local checkpoint, not hosted acceptance. The staged `20261111-fiscal-retention-rc1` archive was frozen before this slice and does not contain invoice suggestions.

## Implemented boundary

The fiscal detail requests candidates through a billing-owned projection. The query applies current tenant/provider invoice-read authority, `MANUAL`/`DRAFT`, currency and exact numeric payable amount before both pagination and the global `NONE`/`ONE`/`MANY` probe. Number/date disagreements remain visible but cannot be selected for association. Cursors are signed and bound to tenant, provider, inbox identity/version and query. Existing explicit link/unlink commands remain authoritative; suggestions do not validate fiscal documents or create or approve a payable.

## Native evidence

- Backend owner ran the fiscal application native suite against the isolated PostgreSQL 18 instance on port 56432 with Go 1.27.4. The suite covers multi-page keyset ordering/global multiplicity, exact decimals, provider/sponsor scope separation, disabled unrelated manage authority, source revocation, query/version cursor binding, already-linked selection refusal and invoice-state changes. It did not use the hosted database.
- Root extended `TestFiscalInboxAuthenticatedLifecycle` through the composed authenticated router: clean-document import, `NONE`, `ONE`, `MANY` with page size one, disabled number mismatch, next-page exact match, no-store headers, stale cursor 412 after linking, already-linked disabled, source/read revocation 404 and expired grant 403. Existing invoice source/status/amount/version and retained-source/audit assertions still pass. Receipt: `tmp/full-acceptance-20261110/project-fiscal-candidates-http.log` and `.exit`; PASS, test 6.47 s, package 6.662 s, exit 0.
- Affected fiscal application/transport, billing and API lint: `project-candidates-go-lint.log` / `.exit`, **0 issues**, exit 0.

## Independent interface review

The backend owner independently reviewed the interface and found four usability/state defects before release: an idle disabled query left a permanent spinner; successful refresh could retain a removed selection; candidate cursor 412 lacked a reset action; and rounded money hid significant XML decimal tails. The frontend owner corrected them and added focused regression tests. The exact XML amount is now labeled `XML’deki tutar (yuvarlanmamış)` / `XML amount (unrounded)` beside the localized money display. The selected comparison table stays inside a horizontally scrollable container at phone width.

## Frontend and browser evidence

- `pnpm exec vitest run src/fiscal/FiscalInboxFlow.test.tsx` from `web/apps/backoffice` passed **12/12**. These are mocked component flows: import/link/unlink continuity, empty and globally multiple candidate pages, disabled number/date mismatch, current linked invoice, source decimal tail, stale version/412 reload, same-version candidate removal and 403 hiding. They do not exercise the real API.
- `pnpm exec playwright test --config tests/e2e/playwright.config.ts tests/e2e/fiscal-inbox.spec.ts --project chromium` passed **4/4** in 18.2 s. It uses isolated synthetic browser fetch responses. The candidate cases prove `NONE` and exact XML amount, `MANY` with disabled mismatch and next-page exact match, keyboard selection followed by an explicit link command, already-linked disabled state, and 403 after a conflict hiding stale rows. Desktop and 390 px phone checks found no document horizontal overflow after the comparison layout fix. This is browser interaction and layout evidence, not live API acceptance.
- Browser screenshots and the command receipt are archived at `tmp/full-acceptance-20261110/fiscal-candidate-ui/`: `candidate-none-desktop.png`, `candidate-mismatch-desktop.png`, `candidate-selected-phone.png`, `candidate-linked-phone.png`, and `candidate-revoked-desktop.png`. The selected-phone PNG SHA-256 is `0A5D9200356BA2654500C4C643B6C906A6AC16619F7E4FD63103E3B51C53FCE7`.
- `pnpm --filter @kapsora/backoffice typecheck`, focused ESLint on the fiscal detail/component test/browser spec, and focused Prettier checks passed. The real authenticated HTTP candidate lifecycle is the separate native receipt above; none of the 12 component or four browser cases is counted as that API test.

## Dependency scan

The new isolated XSD dependency was present during `go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 -json ./internal/... ./cmd/... ./api/generated/...`, Go 1.27.4, database timestamp `2026-11-11T02:51:11Z`. Root parsed every JSON object in `project-xsd-dependency-vuln.log`: ten module-only finding objects, all trace depth one, zero reachable-symbol findings. This is not a claim of zero advisories or a review of the XSD engine itself. The engine has its own acceptance gate.

## Remaining boundary

Candidate suggestions do not close the full M8 validation, signature, synthetic gateway, matching or response/SLA plan. No new deployed version or customer-role write acceptance is claimed here. Financial integration, backup work and live MEDIGAP remain excluded.
