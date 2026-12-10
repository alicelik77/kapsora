# Synthetic fiscal release candidate — 2026-11-12

Release: `20261112-fiscal-synthetic-rc2` is now active. Local checks and the finite hosted acceptance gates passed; see [active acceptance](fiscal-synthetic-active-acceptance-20261112.md) for the 12 November activation evidence. The historical staging notes below are retained. Accounting, backups, live MEDIGAP and M11 remain outside this work.

## Delivered and verified locally

- Current-source-authorized invoice suggestions; bounded offline XSD evidence; stateful synthetic mailbox; bounded signature integrity and explicit test-signer evidence; separate maker/checker response, transactional delivery and acknowledgement; simulator deadline and worklist integration; durable synthetic matching and resumable traces.
- Four actual authenticated API journeys passed together in 24.214 seconds. They use the real document upload/completion and fiscal persistence paths with a disclosed deterministic test scanner, not hosted ClamAV.
- The frozen-source matching small/1,000-case and financial fingerprint gate passed in 93.72 seconds; composed response/matching fingerprint checks passed in 11.91 seconds. The 1,000 sources yielded 960 correct unique matches, 20 deliberate ambiguities, 10 unknown suppliers and 10 unmatched, with zero oracle errors. Required invoice, allocation, settlement/recovery, payment and reimbursement tables are present in the snapshot; all tenant billing/claim content fingerprints stayed unchanged. These isolated financial baselines are empty.
- Broad native package regression passed for fiscal application (196.837 seconds), fiscal parser/matcher/mock/signature/validation/HTTP, workflow application (70.647 seconds), workflow HTTP (34.046 seconds), scheduler (4.252 seconds) and worker. That run exposed a demo repeat-seeding defect; it was fixed rather than waived. The targeted three-run seed test passed in 7.840 seconds and the full demo package passed in 162.075 seconds. Existing invoice allocations are now verified and reused before a new claim is created; duplicate business rules remain unchanged.
- 44 focused fiscal/mailbox/matching UI tests and 25 worklist tests passed. Seven isolated Chromium cases cover desktop/mobile interaction, explicit enrollment, versioned commands and result navigation. Browser fixtures are separate evidence from actual API/native tests. Technical identifiers are collapsed; simulator time is explicit; no top-of-page help block was added.
- Final scoped Go lint returned zero issues; frontend typecheck and scoped ESLint passed. The Go 1.27.4 symbol scan recorded zero reachable findings and ten module-only advisories; it is not a zero-advisory claim.

Details: [composed API](fiscal-composed-api-verification-20261112.md), [matching/oracle](fiscal-synthetic-matching-96-rehearsal-20261112.md), [independent matching review](fiscal-synthetic-matching-independent-review-20261112.md), [SLA](fiscal-mock-response-sla-r3-20261112.md), [UI](fiscal-matching-sla-ui-20261112.md), [signature review](fiscal-signature-independent-review-20261112.md).

## Package verification

`dist/celikpanel/20261112-fiscal-synthetic-rc2/` contains the static Linux amd64 `server`, embedded backoffice/provider/member applications, complete source archive and manifest. No cgo, dynamic interpreter or shared-library dependency was found. The 2,258-entry source archive passed path/symlink/credential safety checks and rebuilt successfully from its extracted root.

- Binary: 50,344,096 bytes; SHA-256 `0b292dbaaa56a74609567772a6bb57ee0359e95bc24cb181c469ef3eb1ae68a1`.
- Source archive: SHA-256 `f7a2f75478f8c267117e0f172af25f6eb97bca66112de6e91c13361c019344d8`.
- Linux process smoke: `/health` answered in 0.230 seconds with database/scanner unavailable; all three embedded applications served; uninitialized API returned 503; SIGTERM exited successfully in 0.007 seconds.
- Receipt files: `tmp/bioindex-deployment/fiscal-synthetic-rc2-panel-package-verification.json` and `fiscal-synthetic-rc2-manual-linux-smoke.json`. The first rc1 build was rejected by the source-change guard after a test-helper formatting fix; it must not be uploaded.

## Activation boundary

Staged successfully at 2026-11-11T23:05:12.246849+00:00 to `/3/app/bin/server`, permission 755, with the full remote file read back and SHA-256 matched. The previous staged retention binary is preserved at `/3/app/bin/server.rollback-20261111-fiscal-retention-rc1`; the public directory was unchanged. Upload/readback status is recorded separately in `tmp/bioindex-deployment/fiscal-synthetic-rc2-panel-upload-receipt.json`. Do not infer activation from the file being present. The last pre-upload public check at 2026-11-11 22:48:45 UTC returned healthy/ready with old closure frontend assets; those identical assets alone cannot distinguish closure rc1 from rc2.

After staging, the site owner uses CelikPanel → bioindex.net → Programlar → Yeniden başlat. No environment or encryption-key change is required. Then verify readiness, active hashes, migration status through 000096 and the intended users' allowed/refused workflows before calling the new hosted candidate ready. A preserved old binary is not a database rollback plan after new migrations; never restore an older executable alone against a schema above its supported ceiling.

Post-upload public check at 2026-11-11 23:05:43 UTC: health and readiness passed; all three applications still served closure rc1/rc2-compatible old assets. The new synthetic RC2 is not active. This is recorded in `tmp/bioindex-deployment/fiscal-synthetic-rc2-staging-live-check.json`. Independent frozen-source S2 review found no concrete blocker within its documented synthetic boundary; it did not rerun tests or assert production trust.

## Explicit remaining boundaries

Official rule semantics remain UNAVAILABLE: the acquired rule compiler omits nine top-level assertions. Production signer trust/revocation, real fiscal transport/contracts and automatic real payable creation are not established by this simulator. External security/customer acceptance, formal capacity targets and hosted storage/scanner checks retain their separate gates. Synthetic outcomes never promote a source to full fiscal VALIDATED status.
