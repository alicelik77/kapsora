# RC8 completion release — 2026-11-11

## Change and boundary

The hosted inpatient test found that a canonical contract publisher could not read an UNDER_REVIEW version before publishing it. RC8 permits that review, applies parent-version visibility to child terms, preserves draft privacy and mutation permissions, and renders service codes when the publisher cannot read the catalogue. See [the defect and verification record](contract-publisher-visibility-20261111.md).

RC6 remains the last confirmed active build until operator restart and a fresh live check. RC7 was verified but never uploaded; RC8 includes the corrected tests and mock API parity. No migration or environment-variable change is required.

## Artifact

- Version: `20261111-completion-rc8`.
- Binary size: 41,472,160 bytes.
- Binary SHA-256: `8fae55255c5b0f6cfcc1f90c785552fd273e16bb78684f0d75a2162a5d184985`.
- Source fingerprint: `6c22477950ae7460ff25743eebead4a47e2c983dc8e1b10c7d3d571b82761f99`.
- Source archive SHA-256: `94f31894d5a9ad7bbca32e4b5411f4fbd8a75af8910105cf9dfda20b26486f9b`.
- Package: `dist/celikpanel/20261111-completion-rc8`.

## Executed verification

| Check | Evidence | Result |
|---|---|---|
| Full contract application and HTTP packages, real PostgreSQL | `tmp/completion-20261110/contract-publisher-visibility-native-db-rc8.log` | PASS, database assertions executed |
| Contract UI, publisher without catalogue or management permission | `tmp/completion-20261110/contract-publisher-visibility-ui-rc8-final3.log` | 6 PASS |
| Backoffice TypeScript | `tmp/completion-20261110/contract-publisher-visibility-tsc.log` | Exit 0 |
| Changed Go and UI lint | `tmp/full-acceptance-20261110/completion-rc8-contract-lint.log`, `completion-rc8-contract-ui-lint.log` and their exit receipts | Exit 0 |
| Independent Sol review | Final review recorded in this session and defect note | No remaining material finding |
| Full release build | `tmp/full-acceptance-20261110/completion-release-build-rc8.log` | PASS, source stable during build/package |
| Static Linux ELF, source archive and extracted-source rebuild | `tmp/bioindex-deployment/completion-rc8-panel-package-verification.json` | PASS |
| Linux manual-mode lifecycle | `tmp/bioindex-deployment/completion-rc8-manual-linux-smoke.json` | Health 0.224 s, three SPAs, uninitialized API 503, SIGTERM exit 0 in 0.007 s |

Earlier fast Go runs skipped database cases and are not database evidence. The first actual DB run and intermediate UI failures remain preserved in the defect packet; corrected reruns above are the passing evidence.

## Completed hosted member packet on RC6

`tmp/completion-20261110/hosted-onboarding-rc6-20261111-a5` records public invitation acceptance, own/foreign-person boundaries, password change and old-password refusal, logout, enrollment, scanned receipt, reviewed reimbursement and PAID terminal state. The final tenant-scoped audit records one accepted invitation, zero open invitations, one MEMBER/PERSON grant, no foreign-person grant, and all three wallets reconciled with zero reserves. HEALTH_MONEY consumption is exactly 125.50 once. These RC6 results support unchanged behavior; they do not claim RC8 activation.

## Pre-activation runtime gates (historical; completed below)

1. Verify staged binary readback, then operator restart and active RC8 backoffice assets/readiness.
2. Resume the original owned inpatient fixture; publisher must read the submitted version and exact price with its own session before publication. Do not substitute the maker's ETag.
3. Finish admission, extension, early discharge and claim continuation; reconcile owned unit ledgers and room capacity.
4. Replay affected role read boundaries on the active successor and publish the final assertion/environment report.

## Final hosted runtime closeout — 2026-11-11

The runtime gates are complete on active RC8. The live receipt confirms `20261111-completion-rc8`, healthy/ready status, matching Backoffice/Provider/Member assets and no restart required (`tmp/bioindex-deployment/completion-rc8-staging-live-check.json`). The owned inpatient continuation and subsequent read-only wallet/capacity reconciliation passed; see [hosted clinical supplement](hosted-clinical-admission-supplement-20261110.md) and [finite-baseline result crosswalk](customer-test-validation-20261111.md). All 17 role read-boundary checks passed on RC8 (`tmp/full-acceptance-20261110/roles-active-rc8-20261111.log`, 18/18).

This closes the finite baseline with its documented per-assertion evidence boundaries and local/native fallbacks. It does not claim every possible permutation, all-role write workflows, universal bug freedom, real email delivery, or testing against real people or records. Manual email-accounting/backup behavior remains excluded. Professional-help and inline tips are separate work in progress, not an RC8 deployment claim.

No whole-product completion is claimed until those runtime gates pass.
