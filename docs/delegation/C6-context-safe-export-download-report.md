# C6 context-safe export download

Date: 2026-11-10. Status: **bounded local acceptance passed**. The change addresses the backoffice export download lifecycle after the signed download request, including context changes and byte-transfer errors. The implementation is now active; local download behavior and hosted read-only screen acceptance are distinguished below.

## User-visible result

The download action checks the current actor, tenant and grant context before starting and again after asynchronous work. A pending action cannot be duplicated. Failed byte retrieval exposes a recoverable error and retry while retaining the `AUDIT` purpose; it does not show a success watermark or trigger a download. Successful retrieval delivers the expected synthetic bytes. Blob URL cleanup is bounded to 60 seconds, including cancellation paths.

## Evidence

- Focused `ExportsDownloadPage.test.tsx` plus existing M7 coverage passed **26/26**. Backoffice TypeScript, lint and formatting checks passed.
- Independent `overnight_review_sol` accepted the current-context checks before the request and after asynchronous completion, duplicate-action guard, error/retry behavior and bounded blob cleanup.
- Root's final local browser run passed **2/2 in 13.1 seconds**. It verified the synthetic download bytes, retry with the `AUDIT` purpose, no failure watermark and no page errors. The phone failure state and desktop recovery state were visually inspected. See [browser log](../../tmp/bioindex-deployment/continuation-c6-final-browser.log) and [exit receipt](../../tmp/bioindex-deployment/continuation-c6-final-browser.exit); screenshots are under `test-results-continuation-c6-final/`.
- All eight workspace typechecks passed. See [typecheck log](../../tmp/bioindex-deployment/continuation-typecheck.log) and [exit receipt](../../tmp/bioindex-deployment/continuation-typecheck.exit).

## Limits and release status

`20261110-continuation-rc1` is active. The 2026-11-10 07:10:21 UTC check matched all three public app assets to the candidate and returned health/readiness OK with `restartRequired: false`. The subsequent actual-hosted read-only run passed five roles and 58 desktop/mobile views, including the financial reviewer's reconciliation and empty export list. The selected financial screenshots were visually inspected.

No hosted export was created or downloaded. The byte-transfer, failure/retry and stale-context behavior remains established by the local synthetic component/browser tests above; hosted list access is a separate bounded proof. Neither establishes full institutional acceptance or all export workflows. See the [activation acceptance](../../tmp/bioindex-deployment/continuation-activated-acceptance.json) and [combined closeout receipt](../../tmp/bioindex-deployment/continuation-closeout.json). No further operator restart is required.
