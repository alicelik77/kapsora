# Person clinical access-history completion — 12 November 2026

Status: **`20261112-access-history-rc1` is active; local acceptance and the finite read-only hosted acceptance passed. No restart is pending.** The active version was verified at 14:19:06 UTC after the user's restart.

## Problem and change

The person's clinical access-history tab previously requested 100 records and ignored the API continuation cursor. Older entries were inaccessible from this screen. The replacement follows cursors on request, keeps already loaded rows during a recoverable continuation failure, suppresses duplicate boundary records and distinguishes a stalled cursor from the genuine end of history. Narrow screens use cards with outcome, actor, purpose and reason.

Person and authorization-context changes reset the history. Selective cancellation/cache removal covers the person history and the existing tenant-wide access-log view; the latter also resets its page cursor on a context change. Server-side exact tenant-wide `audit.read` authorization remains authoritative. Flattened frontend permission/scope arrays are not used to invent grant provenance.

The existing right-side help drawer has English and Turkish instructions for this tab. It does not add a top-of-page help box.

## Acceptance boundaries

- Native acceptance uses disposable PostgreSQL at `127.0.0.1:56432`, API at `127.0.0.1:58781` and Vite at `127.0.0.1:5209`.
- The browser fixture creates a fresh synthetic person through the API and explicitly seeds 105 synthetic audit records into that disposable database. This tests audit-history retrieval and presentation; it does not claim that 105 actual clinical reads produced those fixture rows.
- Required checks cover the 100/5 page boundary, tied timestamps, denied outcomes, no missing/duplicate records, desktop/mobile presentation, person/context changes with delayed responses, refusal after a cached page, continuation retry and the existing security page.
- This packet makes no hosted business-data changes, sends no email and adds no database migration. Packaging, staged-file verification and active-version acceptance remain separate gates.

## Executed local acceptance

- Focused person-history and shared security-page tests: **2 files, 15 tests passed**. Receipt: `tmp/full-acceptance-20261110/access-history-vitest.log` and `.exit` (0). Cases include duplicate boundaries, repeated cursor, initial/continuation/refresh errors and retry, 403 after cached data, person changes during pending reads, same-actor scope changes away/back and delayed responses from an old context.
- Current-source bilingual help and route-selection tests: **4 passed**, including the exact Turkish title. `/people/new` and other tabs retain their own help.
- Backoffice TypeScript, scoped ESLint and formatting all passed. Receipts: `access-history-tsc`, `access-history-lint`, `access-history-format` under the same evidence directory, all exit 0. Lint/format include the help routing and translations.
- Native application exact-audit-authority tests and native HTTP access-log tests passed on the disposable database. Receipts: `person-access-history-native-authority` and `person-access-history-native-transport`, both exit 0.
- Real Chromium/API acceptance: **1 passed**, final runner total **5.9 seconds**, exit 0. Receipt: `person-access-history-final.log` and `.exit`. The test proves 100 + 5 rows, equal-timestamp ID ordering across the cursor boundary, two denied records, no duplicate IDs, older/end UI states, 390 px cards without document overflow, the right-side help drawer and separate tenant-wide security page next/previous navigation.
- An intermediate browser failure caught literal question marks replacing Turkish characters in the new help copy. The copy was repaired without weakening the assertion; the failure receipt is retained as `person-access-history-help-encoding-failure`. A final copy-only wording edit after the browser run aligned the instruction with **Eski kayıtları yükle** and simplified the permission explanation. The current-source help tests and formatting passed after that edit; those final sentences were not rerun in the browser.
- Independent Sol review of authority-context keys, cache cancellation/removal, late responses, refusal handling, cursor-cycle handling and the shared security page found no further reproducible issue in this packet. Root visually inspected desktop, mobile and help screenshots.
- Owned API/Vite processes were stopped, the temporary runtime secret file was removed and the fixture test exited 0. PostgreSQL was left running. No hosted records were changed.

Screenshots: `test-results/new-local-person-access-hi-e60b5-cates-on-desktop-and-mobile-chromium/`.

## Package and deployment

The source-stability guarded release build, static Linux amd64 verification and extracted-source rebuild passed with Go 1.27.4. The source archive contains 2,283 entries and passed path/type/secret-file checks. The supplied deployment credentials were absent from the archive and binary.

- Version: `20261112-access-history-rc1`.
- Binary: 50,507,936 bytes; SHA-256 `954f3b2bfe35072e3efb4cf86a7c319c21f006b99ec72339e8eb5db241cd8e8f`.
- Source archive SHA-256: `c24c4531304051066c3bd9e343da485cb011a3af0a56b39f6d56241b8189e576`.
- Local Linux packaged smoke: `/health` returned within 0.778 seconds with database/scanner unavailable; all three embedded applications served, uninitialized API returned 503, SIGTERM exited 0 in 0.017 seconds.
- SFTP staging completed at **13:53:16 UTC**. The prior known binary hash was checked, the replacement was read back and hash-verified, mode is 755, and `public_html` was unchanged. Rollback: `/3/app/bin/server.rollback-20261112-crl-completion-rc4`.
- At **13:53:27 UTC**, all three public application hashes still identified the previous rc4 release; health/readiness and password demo mode remained good. This is expected before restart, and is not active acceptance of the new package.

Receipts are under `tmp/bioindex-deployment/`: `access-history-rc1-panel-package-verification.json`, `access-history-rc1-manual-linux-smoke.json`, `access-history-rc1-panel-upload-receipt.json`, and `access-history-rc1-staging-live-check.json`. Build/upload process logs and exit codes are under `tmp/full-acceptance-20261110/access-history-*`.

The browser-control inventory reported that the browser access host is unavailable. The user restarted the existing program through the panel; no setting or key change was requested.

The pre-activation 14:03:53 UTC check still identified rc4. After the user's restart, the 14:19:06 UTC check matched **all three served application asset hashes** to access-history rc1; health/readiness passed and password-based demo mode remained enabled. Receipt: `access-history-rc1-staging-live-check.json` now records the active version and `restartRequired: false`.

## Hosted read-only acceptance

`tests/e2e/hosted-person-access-history-optin.spec.ts` passed **1/1**, 18.6 seconds for the case / 22.3 seconds total, exit 0. Receipt: `tmp/full-acceptance-20261110/access-history-hosted-active-r2.log` and `.exit`. An earlier invocation failed before test execution because the CLI parsed the file argument as a project; the corrected invocation used `--project=chromium`.

The real browser signed in as the demo administrator, selected an existing person, compared the UI's access-history response IDs and rendered count with a direct authenticated API read, checked the terminal-page state where applicable, opened the Turkish help drawer at 390 px without document overflow, and read the separate tenant-wide security history. The spec can follow one additional cursor if present; no separate claim that the selected hosted person had over 100 events is made. That boundary is proved by the distinct 105-event native fixture above.

Business-write browser requests were blocked by the test, and none were attempted. Direct API calls were GETs; authentication POSTs were allowed. No synthetic data was seeded on the host, and no email or financial command was sent. This is a scoped read-only journey, not a whole-database fingerprint or a rerun of every historical suite.

Root inspected the hosted mobile help capture at `test-results/hosted-person-access-histo-04930-tenant-audit-without-writes-chromium/person-access-history-help-390.png`. The current Turkish title and layout render correctly. This closes activation and hosted acceptance for this packet.
