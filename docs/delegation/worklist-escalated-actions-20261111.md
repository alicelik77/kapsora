# Escalated work-item actions — 2026-11-11

The payer's overdue worklist exposed **Claim** on `ESCALATED` items. The server correctly rejected the command with `WORK_ITEM_TRANSITION_INVALID`: the workflow transition table permits claim only from `OPEN`, and reassign only from `OPEN` or `CLAIMED`. The screen incorrectly treated `ESCALATED` as open.

The shared desktop/card action renderer now matches those existing transitions. Escalated rows retain authorized record links and show a short Turkish/English explanation instead of unsupported commands. No transfer destination is invented; escalation without a configured destination is distinct from moving a live item to another queue. Existing owner release/complete behavior and backend transitions are unchanged. No work items were modified to repair the display.

Validation:

- Worklist UI: 6/6 tests passed, including an unsupported reconciliation aggregate and a stale OPEN row becoming ESCALATED before claim. The refused command preserves status/version; the refreshed row removes Claim. Earlier test-edit failures are preserved in the trial logs.
- Existing M4 UI: 15/15 tests passed; mock workflow contract: 41/41 passed.
- Targeted ESLint and final backoffice typecheck passed.
- `20261111-worklist-actions-rc1` built with the source consistency check; static Linux binary and extracted-source compilation passed. Linux startup health passed in 0.180 seconds and SIGTERM shutdown in 0.007 seconds.

Logs are under `tmp/full-acceptance-20261110/`: `worklist-actions-ui-final-2`, `worklist-actions-m4-ui`, `worklist-actions-mock-transitions`, `worklist-actions-typecheck-final`, `worklist-actions-release-build`, and `worklist-actions-package-verification`.

Upload and complete byte readback passed at 14:40:04 UTC. Receipt: `tmp/bioindex-deployment/worklist-actions-rc1-panel-upload-receipt.json`; binary SHA-256 `0145c03c2bf56ccaeb8055ddb3f1e69e61bdc927015689aaf8fcbd610fdb3e71`. The previous MEDIGAP rc2 binary is retained and verified for rollback. Manual restart was requested; activation and the prepared read-only payer overdue desktop/mobile browser check (`tmp/worklist-escalated-hosted.spec.ts`) are not yet claimed passed. That check blocks work-item mutations and verifies the exact screenshot scenario without claiming customer work.

## Hosted closure

After the user's restart, the 14:42:33 UTC check confirmed `20261111-worklist-actions-rc1` active, all three application asset hashes matching, health/readiness passing, and no restart pending. The authenticated payer overdue browser scenario then passed (1/1, 11.9 seconds). All four ESCALATED items showed the explanation without unsupported action buttons at both 1440px and 390px; there was no error alert or horizontal overflow. Zero work-item mutations were attempted. Both screenshots were visually inspected.

Evidence: `tmp/bioindex-deployment/worklist-actions-rc1-staging-live-check.json`, `tmp/full-acceptance-20261110/worklist-escalated-hosted-final.log`, `tmp/full-acceptance-20261110/worklist-escalated-hosted.json`, `tmp/worklist-escalated-1440.png`, and `tmp/worklist-escalated-390.png`. This closes the displayed-action defect; it does not change the underlying escalation or business-resolution policy.
