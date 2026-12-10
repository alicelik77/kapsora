# C1 reconciliation history — bounded local result

Date: 2026-11-10. Status: **source review, focused tests and local desktop/phone browser acceptance passed.** These changes were made after RC3 and are not part of the currently active hosted package.

## Behavior

The backoffice reconciliation history now reads status, scope and cursor from validated URL state. Users can continue through server pages, return to the first or previous page, and use browser history after changing a filter or opening a run. Changing status or scope clears the old cursor. A deep-linked cursor without local navigation history offers a first-page action.

Transient read failures offer retry and may retain the last loaded page only for the same actor, tenant, permission/scope context and filter. A forbidden response, lost `report.read` permission, or same-actor scope change hides the old rows and navigation while the replacement read runs. Query keys include `directoryContextKey`; existing reconciliation query invalidation prefixes and server-reported totals/amounts are preserved. This remains a read-only history screen and adds no export, scheduler command, reconciliation write or financial calculation.

## Evidence

- The owner reports the new focused `ReconciliationListPage.test.tsx` cases passed **8/8**. They cover pagination beyond 100 runs, validated status/scope/cursor, URL and browser history, detail return, deep cursor, transient retry, forbidden/permission loss and same-actor scope/actor changes.
- The owner reports a combined focused run passed **16/16**. The combined count includes the new cases and is not an additional 16 tests.
- Independent `recent_ui_review_sol` source review approved the changes without rerunning tests.

- Root's two local browser scenarios passed **2/2 in 14.8 seconds**. The run exercised reconciliation status/history and tenant-scope/detail/back navigation, plus the adjacent payer-list views. The `run-desktop.png` and `run-phone.png` screenshots were manually inspected; no business writes were sent. See [`continuation-c1-browser.log`](../../tmp/bioindex-deployment/continuation-c1-browser.log) and the ignored screenshots under `test-results-continuation-c1/`.

The hosted RC3 journey remains earlier evidence and does not include C1. These browser checks use the local mock and do not establish a hosted deployment or business-data reconciliation.

## Limits

This is a bounded frontend source/test result. It does not establish a hosted deployment, historical reconciliation completeness, scheduled-job correctness, financial settlement accuracy, or full PC-05/DR/institutional acceptance. The historical 2026-10-30 health scheduler gate remains separately **NOT VERIFIED**.
