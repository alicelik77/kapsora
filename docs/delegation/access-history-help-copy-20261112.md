# Access-history help wording — 12 November 2026

The post-activation help review found a bounded copy inconsistency: the guide used a different label from the older-record button, and the refused-access caution described authority instead of a refusal. English also retained a malformed possessive and implementation terminology. This is a copy correction, not a new access-history feature or a reopening of the earlier data/authority acceptance.

Only the `personAccessHistory` entries in the Turkish and English help catalogues changed. Both guide and section now use the actual **Eski kayıtları yükle / Load older events** and **Yeniden dene / Retry** labels. Refusal and authority explanations are separate. Other help entries were compared with the prior release archive and are unchanged.

The existing help suite passed **4/4**, exit 0 (`tmp/full-acceptance-20261110/access-history-help-copy-unit.log` and `.exit`). Both JSON files parse. No new permanent copy tests or repeated backend campaigns were added. Historical ROADMAP/customer-demo pages now point readers to the current completion register while retaining their dated receipts.

## Candidate package

`20261112-access-history-rc2` passed the source-stability guarded release build, static Linux amd64 checks and an extracted-source rebuild with Go 1.27.4. Linux startup with unavailable DB/scanner returned health in 1.277 seconds, served all three embedded applications, returned 503 for the uninitialized API, and exited 0 on SIGTERM in 0.064 seconds.

- Binary SHA-256: `bb7be8810d6862b7f71ad1e61dd20a4a3ada7f6526f62e77968854c916ee349d`.
- Source archive SHA-256: `22c96feb1f10cf338554afd7398e30d26a58ba810d614f15d86a723ad677995a`.
- Source entries: 2,284.
- Archive delta: the two help catalogue entries and rebuilt web assets. The previously verified local observation fixture test is additionally included in the source archive; it is not compiled into the runtime. No other production source change was found.

Receipts: `tmp/bioindex-deployment/access-history-rc2-panel-package-verification.json`, `access-history-rc2-manual-linux-smoke.json`, `access-history-rc2-source-delta.json`; build/package logs and exit codes are under `tmp/full-acceptance-20261110/access-history-help-copy-*`.

## Visual preview

The actual mock-backed application panel was captured at 1440 px and 390 px. It uses the corrected Turkish action names and refusal explanation; the drawer fits both viewports with no horizontal overflow or page error, and no top-of-page guide is introduced. Root inspected both screenshots. The capture made zero non-loopback requests, used synthetic mock data only, and the owned Vite process was stopped afterward.

Evidence: `tmp/help-copy-preview/visual-receipt.json`, `help-tr-desktop.png`, `help-tr-mobile.png`; English/Turkish comparison with actual control labels: `tmp/full-acceptance-20261110/help-copy-review.log`.

## Deployment state

The rc2 binary was uploaded to `/3/app/bin/server`, mode 755, and read back successfully at 15:36:25 UTC on 12 November 2026. The prior verified rc1 binary is retained as `server.rollback-20261112-access-history-rc1`; public_html was unchanged. See `tmp/bioindex-deployment/access-history-rc2-panel-upload-receipt.json`.

The read-only check at 15:36:57 UTC found health `ok`, readiness `ready`, password demo mode, and all three application asset hashes matching **rc1**. Therefore rc2 is staged and awaits a panel restart. The browser access host was unavailable when panel control was attempted; no panel mutation was made. No rc2 hosted acceptance is claimed from the local package or preview checks. Evidence: `tmp/bioindex-deployment/access-history-rc2-staging-live-check.json`.

## Activation and hosted acceptance

The staging state above was superseded after the user's restart. At **15:41:49 UTC on 12 November 2026**, all three served application asset hashes matched **`20261112-access-history-rc2`**, health was `ok`, readiness was `ready`, and password demo mode remained enabled. No restart is pending. Receipt: `tmp/bioindex-deployment/access-history-rc2-active-live-check.json`.

The existing read-only hosted Chromium/API journey passed **1/1**, 11.2 seconds (12.2 seconds total), exit 0: existing person history API/UI agreement, available continuation or terminal state, Turkish help with the corrected older-record label at 390 px without horizontal overflow, and tenant audit access. Root inspected the resulting mobile help screenshot. Business writes were blocked by the browser guard and none were attempted; authentication was permitted. This is finite read-only acceptance, not a new hosted 105-event fixture or all-role workflow campaign.

Evidence: `tmp/full-acceptance-20261110/access-history-help-copy-hosted.log` and `.exit`; `test-results/hosted-person-access-histo-04930-tenant-audit-without-writes-chromium/person-access-history-help-390.png`. This copy correction is complete within the recorded scope.
