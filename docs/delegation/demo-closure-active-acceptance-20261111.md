# Demo closure active-release acceptance — 2026-11-11

**Open acceptance defect:** The subsequent rendered worklist inspection found completed synthetic work items in the `overdue` view. The SQL list predicate checks the due date without excluding terminal states. The API operation and role-read receipts below remain valid, but final customer-demo closure is pending the bounded filter fix and its deployed verification. Blank earlier screenshots are not visual proof.

## Activation

`20261111-demo-closure-rc1` is active on `bioindex.net`. The 16:46:08.527745 UTC live check reports health/readiness `ok`/`ready`, matching asset hashes for backoffice, provider, and member, and `restartRequired=false`: [live check](../../tmp/bioindex-deployment/demo-closure-rc1-staging-live-check.json). The earlier 16:32 staging check that showed the prior version active and restart required is retained as a historical checkpoint.

## Hosted escalated-work resolution

The owned synthetic hosted acceptance run `E202611119ECADF9F` passed through authenticated API operations against the active candidate: [browser acceptance log](../../tmp/demo-closure-hosted/acceptance.log), [receipt](../../tmp/demo-closure-hosted/acceptance.json). It exercised supervisor recovery of an escalated work item followed by ordinary completion, and acknowledgement of an escalated reconciliation finding. The reconciliation run remained immutable, each owned item reached its intended terminal state, and the receipt reports no unrelated work-item change. Browser navigation was used for context; business mutations were API-level. The captured before/after images were blank and are not accepted as visual evidence.

Cleanup revoked the owned identity and grants, deactivated its queue, retained the audit rows, and left both synthetic work items terminal: [cleanup receipt](../../tmp/demo-closure-hosted/cleanup.json). Post-cleanup verification reports seven pre-existing escalated work items still present; the workflow did not mutate those pre-existing items: [verification](../../tmp/demo-closure-hosted/post-cleanup-verification.json). The count of seven is a later database-wide observation and is not the four-item set from the earlier display-only worklist screenshot scenario.

## Hosted HTTP/API document-byte delivery

The active-release HTTP/API check passed 1/1. The authenticated logical URL returned the exact 624-byte synthetic document with the expected SHA-256; a foreign role, anonymous access, and a URL retained after logout were refused. `no-store` and `nosniff` were present: [test log](../../tmp/full-acceptance-20261110/final-closure-active-document-r2.log), [exit code](../../tmp/full-acceptance-20261110/final-closure-active-document-r2.exit), [evidence](../../tmp/demo-closure-hosted/document-delivery-evidence.json). The test uses Playwright request/API contexts, not a browser page. This validates this hosted fixture and route behavior, not external S3 or scanner services.

## Current role-read regression

The 17 canonical roles passed allowed/refused reads on the active release, 18/18 including the fixture manifest, in 1.4 minutes: [log](../../tmp/full-acceptance-20261110/final-closure-active-17-roles-r2.log), [exit code](../../tmp/full-acceptance-20261110/final-closure-active-17-roles-r2.exit). This remains read-boundary evidence, not full write-workflow coverage for every role.

The first document test harness attempt failed preflight because `__dirname` was unavailable in the ESM harness; after correcting the harness, the final run passed. The first role-run attempt lacked the required `baseURL` configuration and made no app requests; it is not counted as an app failure. These attempts remain preserved in their original logs.

## Scope limits

The candidate `20261111-demo-closure-rc2` is active and the bounded E, V, J, and D gates are complete within their named evidence. The 17-role read and document-byte checks above ran on rc1 and remain complementary evidence for unchanged paths; they were not rerun on rc2. The MEDIGAP J acceptance remains cross-surface equivalence, not one all-feature browser journey. Four external S3/MinIO/ClamAV service checks remain unrun; no live S3 or scanner acceptance is claimed. This is bounded customer-demo evidence, not whole-roadmap or institutional completion.

## Follow-up: overdue-filter defect on active rc1

A later read-only visual check on active rc1 showed terminal work in the operational overdue view. The payer view rendered four `ESCALATED` rows on desktop and mobile; the admin view showed zero `ESCALATED` rows. The check submitted no work-item commands: [visual receipt](../../tmp/demo-closure-hosted/read-only-worklist-visual.json). Review traced the defect to an overdue filter that used due date without excluding terminal status, allowing completed/cancelled rows to reappear in the active queue.

A bounded rc2 source fix passed its native overdue/history and queue-permission tests 2/2 in 9.236 seconds, and the M4 mock suite 42/42: [native log](../../tmp/full-acceptance-20261110/final-closure-overdue-native.log), [mock log](../../tmp/demo-closure-hosted/rc2-m4.log). Eight-workspace typecheck and final lint passed. The rc2 static Linux build, extracted-source rebuild, manual smoke, and upload readback passed: [build](../../tmp/full-acceptance-20261110/final-closure-rc2-build.log), [package verification](../../tmp/bioindex-deployment/demo-closure-rc2-panel-package-verification.json), [Linux smoke](../../tmp/bioindex-deployment/demo-closure-rc2-manual-linux-smoke.json), [upload receipt](../../tmp/bioindex-deployment/demo-closure-rc2-panel-upload-receipt.json). The 17:05 staging check was ambiguous because rc1/rc2 frontend assets were identical; it is superseded by the later check below.

## Final rc2 activation and overdue-filter acceptance

At `2026-11-11T17:49:05.899196Z`, the live check identified `20261111-demo-closure-rc2` active, health/readiness `ok`/`ready`, all three asset hashes matched, and `restartRequired=false`: [active receipt](../../tmp/bioindex-deployment/demo-closure-rc2-staging-live-check.json). Fresh owned completed-filter proof distinguished the rc2 backend from rc1.

The hosted regression passed 1/1 in 13.4 seconds (12.4s test). Both known synthetic completed work IDs were absent from the operational overdue view and retained in `overdue=false`, `all`, and `status=COMPLETED` history. No work-item mutations were sent: [test log](../../tmp/full-acceptance-20261110/final-closure-rc2-hosted-overdue.log), [exit code](../../tmp/full-acceptance-20261110/final-closure-rc2-hosted-overdue.exit), [evidence](../../tmp/demo-closure-hosted/overdue-rc2-evidence.json). Root visually inspected the rc2 admin desktop and mobile empty states; mobile had no horizontal overflow: [desktop](../../tmp/demo-closure-hosted/rc2-admin-overdue-desktop.png), [mobile](../../tmp/demo-closure-hosted/rc2-admin-overdue-mobile.png). This closes the bounded E filter gate. The previously captured blank screenshots from the API workflow remain excluded as visual evidence.

A positive read-only payer-view verification also passed 1/1 in 5.8 seconds. It retained four active `ESCALATED` rows at 1440px and 390px, rendered no completed items or invalid Claim control, and sent zero non-session POSTs; the mobile screenshot was visually inspected: [test log](../../tmp/full-acceptance-20261110/final-closure-rc2-hosted-worklist-r2.log), [exit code](../../tmp/full-acceptance-20261110/final-closure-rc2-hosted-worklist-r2.exit), [visual receipt](../../tmp/demo-closure-hosted/read-only-worklist-visual-rc2.json), [mobile screenshot](../../tmp/demo-closure-hosted/rc2-payer.approver-overdue-mobile.png). The initial test harness expected an admin table in the valid empty state and failed; this harness failure is preserved and not counted as a product regression: [initial log](../../tmp/full-acceptance-20261110/final-closure-rc2-hosted-worklist.log), [exit code](../../tmp/full-acceptance-20261110/final-closure-rc2-hosted-worklist.exit). Admin desktop/mobile empty-state screenshots were separately inspected above.
