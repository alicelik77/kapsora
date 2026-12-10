# Completion release RC6 — 2026-11-10

## Deployment status

`20261110-completion-rc6` was uploaded to the authorized bioindex.net site as `/3/app/bin/server` (panel path `app/bin/server`), mode 755. Upload completed at 19:57:43 UTC; the upload receipt recorded the candidate as staged and not yet active. A later live check at 2026-11-10 21:19:48 UTC (2026-11-11 00:19:48 Europe/Istanbul) confirms RC6 is now active. The earlier staged receipt remains historical evidence and is not overwritten.

- Binary: 41,468,064 bytes; SHA-256 `08ac66c68a08a33ff60c3318b5fb1490f78b1fe9c47d5d192c57b775b62f6f2c`.
- Source fingerprint: `58af657c509c7d69f24fcd4ee08dbae88cbb10a38336259ef5d2c4d8fd70f5d6`; source remained identical between build and upload.
- Source archive SHA-256: `d490a57b81394a83bb135cac1d3101df7a34fb2882c96608693ee9cd5268a727`; 1,963 archive entries.
- Previous executable preserved as `/3/app/bin/server.rollback-20261110-full-acceptance-rc2`.
- Replacement readback verified before installation. Public directory unchanged. No credentials embedded in the delivered binary/archive according to the supplied deployment-credential scan.
- Receipt: `tmp/bioindex-deployment/completion-rc6-panel-upload-receipt.json`.
- Active-release receipt: `tmp/bioindex-deployment/completion-rc6-staging-live-check.json`.

## Verification

| Check | Evidence | Result |
| --- | --- | --- |
| Maintained Go packages | `tmp/full-acceptance-20261110/completion-go-unit-frozen.log` | PASS; database-dependent assertions are evidenced separately, not inferred from skipped tests |
| Go lint | `tmp/full-acceptance-20261110/completion-go-lint-clean.log` | 142 maintained packages, 0 issues |
| Frontend aggregate | `tmp/full-acceptance-20261110/completion-frontend.log` | 179 files, 1,318 tests PASS before final keyed-component refinements |
| Final affected UI tests | `tmp/full-acceptance-20261110/completion-ui-focused-rc6.log` | 5 files, 18 tests PASS, including invitation proof/context behavior |
| Final frontend lint | `tmp/full-acceptance-20261110/completion-web-lint-rc6.log` | PASS |
| Final workspace TypeScript | `tmp/full-acceptance-20261110/completion-typecheck-rc6.log` | PASS |
| Final Go lint for RC6 release | `tmp/full-acceptance-20261110/completion-go-lint-release.log` | PASS; 142 maintained packages, 0 issues |
| Static Linux executable and archive rebuild | `tmp/bioindex-deployment/completion-rc6-panel-package-verification.json` | PASS; no dynamic interpreter/library dependency, extracted archive root builds |
| Linux lifecycle | `tmp/bioindex-deployment/completion-rc6-panel-linux-smoke.json` | PASS; health 0.334 s with database/scanner unavailable, all three SPAs served, uninitialized API 503, SIGTERM exit 0 in 0.016 s |
| Additional native expiry/eligibility/document/rejection assertions | `tmp/full-acceptance-20261110/completion-native-five-links.log` | Five non-skipped PASS |
| Financial export content and unrelated-role denial | `tmp/full-acceptance-20261110/completion-native-financial-export-privacy.log` | Native PASS |

The RC3/RC4 candidates were rejected by the source-change guard during final formatting and were not uploaded. RC5 passed packaging/lifecycle checks but was superseded by the final UI lifecycle fixes and was not uploaded.

## Local onboarding boundary

The local member invitation `01a1c6a6-5fff-7030-bca9-bc4c2ec33155` was checked read-only in the dedicated local database under tenant RLS. It is `CANCELLED` (`MANUAL`, delivery `CANCELLED`, not accepted); see `tmp/completion-20261110/local-invitation-status-confirmed.json`. This confirms invitation cancellation only. A local password-change pass was not reverified and must not be claimed from this receipt.

## Activation and readiness

The operator corrected the existing `KAPSORA_INVITATION_DELIVERY_MODE` value to exactly `manual` and restarted the program. The live check at 2026-11-10 21:19:48 UTC (2026-11-11 00:19:48 Europe/Istanbul) reports active version `20261110-completion-rc6`, health `ok`, readiness `ready`, all three application assets matching RC6 hashes, and `restartRequired: false`. Evidence: `tmp/bioindex-deployment/completion-rc6-staging-live-check.json`. The original upload receipt still documents the earlier not-active state.

Manual delivery lets an authorized administrator hand off a reviewed one-time invitation code; it does not send email or verify an email address. The SMTP sandbox restriction remains in force. The 17-role RC6 read regression has passed. S2 A5 hosted onboarding/password/reimbursement and final read-only audit/ledger checks pass: all three member wallets balance with zero reserves; one invitation accepted, zero open; one member grant, zero foreign grants; create/approve/handoff/accept audit events are safely recorded. See `tmp/completion-20261110/hosted-onboarding-rc6-20261111-a5/readonly-final-audit.json`. S3 found a product defect on active RC6: canonical CONTRACT_PUBLISHER GET of an UNDER_REVIEW version returns 404. Source fix is underway with Sol review; RC7 is required for replay. RC6 remains active and no RC7 pass is claimed; final reconciliation remains. Activation is verified, but the finite completion contract is not yet declared passed.