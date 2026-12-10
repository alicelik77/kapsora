# Owned completion verification — 12 November 2026

Scope: the finite work in [Astra's execution plan](../plan/owned-completion-execution-20261112.md). This report distinguishes implemented local behavior from hosted activation and production fiscal assurance. Accounting/external integrations, live MEDIGAP, backup and M11 remain excluded.

**Current status: `20261112-crl-completion-rc4` is active and its finite hosted acceptance passed.** The three app hashes, health/readiness, authenticated fixture capability and the real upload/scanner/signature/CRL/payer journey passed after the user's restart. No restart is pending. See [active acceptance](crl-active-acceptance-20261112.md). Historical staging and withdrawn-candidate notes below are preserved as evidence, not current blockers.

## Completed implementation and independent checks

- **Official-rule source admission:** the executable `cmd/fiscal-rule-audit` checks pinned source/compiler hashes, bounded XML/ZIP structure, references and rule placement. The exact official package correctly fails with ten issues: absent query binding and nine schema-level rules. This is an admission audit, not execution of all official assertions. `Rules=UNAVAILABLE` remains intentional. Root review added bounded memoized graph traversal and pre-hash size rejection. See [audit receipt](fiscal-rule-audit-20261112.md).
- **Direct CRL engine:** bounded offline issuer/leaf/list verification checks signatures, issuer authority, validity, freshness and serial membership, and refuses unsupported or malformed lists. The engine has no network or implicit system trust. Public synthetic v2 artifacts preserve v1 history. An independent Python cryptography/lxml oracle verifies the XML reference/signature, issuer signature and both good/revoked CRLs. See [engine receipt](fiscal-revocation-offline-20261112.md) and `tmp/full-acceptance-20261110/owned-crl-v2-oracle.json`.
- **Application evidence:** migration 000097 adds separate immutable CRL evidence bound to tenant, inbox, source, successful signature evidence and versioned synthetic policy. Requests cannot supply their own issuer, signer or clock. Authorization is checked around work and persistence; reuse cannot override current authority. Native authenticated tests cover history, concurrent replay, runtime and permission refusal, malformed/oversized/foreign inputs and financial isolation. See [application receipt](fiscal-synthetic-crl-application-20261112.md).
- **User workflow:** explicit file selection and verification, distinct good/revoked history, pagination, read-only access, stale-response suppression and compact mobile presentation. Actual browser verification exposed and fixed equivalent timestamp comparison (`+03:00` versus `Z`) and a mobile badge overflow. A real local composed browser/API/database journey passed, including payer read access and write refusal. Its scanner promotion was an explicit fixture step; this is not a new ClamAV acceptance claim.

## Executed evidence

| Check | Result / receipt |
| --- | --- |
| Root independent native application suite | Five top-level tests PASS, 150.608 seconds; `tmp/full-acceptance-20261110/owned-crl-independent-native.log` |
| Root independent composed authenticated API journey | PASS, 17.60 seconds; same log. The transport package's filtered no-tests result is not counted as test coverage. |
| Author final composed journey after no-store refinement | PASS, 19.139 seconds; `tmp/crl-integration-20261112/composed-api.log` |
| Pure rule audit, signature and revocation tests | PASS; `tmp/full-acceptance-20261110/owned-fiscal-pure-final.log` |
| Scoped pinned Go lint | Zero issues; `tmp/full-acceptance-20261110/owned-crl-lint-final.log` |
| Independent fixture oracle | PASS; `tmp/full-acceptance-20261110/owned-crl-v2-oracle.json` |
| Local composed Chromium acceptance | Final fresh journey PASS, 20.8 seconds; `tmp/full-acceptance-20261110/fiscal-revocation-final-browser.log` and exit 0; `tmp/composed-browser-fixture/evidence/local-fiscal-revocation.json`, stage `complete`; desktop/mobile screenshots under `test-results/local-fiscal-revocation-up-df633-KED-CRL-evidence-in-browser-chromium/` |
| Whole-workspace TypeScript check | PASS; `tmp/full-acceptance-20261110/owned-workspace-typecheck.log`. Later fiscal/backoffice checks and provider check also pass. |
| Whole-workspace ESLint | Zero errors/warnings, exit 0; `tmp/full-acceptance-20261110/owned-workspace-lint-final.log`. The later mailbox fixture cleanup also passes scoped lint. |
| Load model checks | 19 PASS, no skips; `tmp/full-acceptance-20261110/owned-load-model-final.log`. This is model/preflight verification, not a capacity run. |

The final browser run used a fresh disposable database and source upload on the final application source, including the ref lifecycle and missing-provider fixes. It explicitly used a scanner fixture promotion, then verified import, signature evidence, both CRL histories, mobile overflow bounds, payer reads and write refusal. Root visually inspected the final mobile capture. Both owned services stopped cleanly, their ports closed, and the runtime fixture secret was removed. Earlier failed runs and the intermediate 10.1-second replay remain defect-finding evidence rather than the final acceptance receipt.

The missing-provider query now returns explicit `null` instead of an invalid undefined React Query result. A focused fallback test covers this case. The CRL asynchronous response guard uses a layout effect with unmount/scope cleanup; six focused fiscal tests and backoffice typecheck passed. Help for the new task lives in the existing right-side help panel in Turkish and English; three help tests passed. Three list-page filter dependencies were stabilized and their scoped lint/format checks passed.

## Broad frontend regression and release gate

**Final workspace regression passed: 192 files, 1,426 tests, zero failures**, exit 0, 2,586.66 seconds; `tmp/full-acceptance-20261110/owned-web-serial-final.log`. Targeted checks also cover the later fiscal provider fallback and mailbox fixture edits. The subsequent fixture identity correction below changes server test artifacts/hash pins, not UI behavior; its affected Go/native/browser checks are separate gates rather than another full UI rerun.

The first bounded workspace run reported 1,401 passed and 16 failed tests across 190 files. Two failures concerned stale test assumptions: canonical financial-reviewer grants and a translation fallback assertion. Six remaining failing files passed all 69 tests when rerun with an adequate serial timeout. A subsequent run exposed that inline Vitest projects do not inherit root timeouts; that interrupted run is not a passing receipt. Per-project timeout correction and a quote-options test with explicitly restricted permissions preserve the intended refusal coverage.

Historical rc2 package gate (subsequently withdrawn for the fixture collision below): release `20261112-crl-completion-rc2` built and passed independent package verification: 2,280 safe source archive entries, required migration/public v2 fixtures/application paths, static Linux amd64 ELF without a dynamic loader, all manifest hashes, and a successful root build from the extracted archive using Go 1.27.4. The local Linux smoke returned health with unavailable dependencies in 0.499 seconds, served all three applications, refused the uninitialized API with 503 and exited on SIGTERM in 0.016 seconds. Receipts: `tmp/bioindex-deployment/crl-completion-rc2-panel-package-verification.json` and `crl-completion-rc2-manual-linux-smoke.json`.

Binary SHA-256: `c46268f8a9472c590ead4b07ebe659078e77a12572f96763998f00d8a037e378`. Source archive SHA-256: `1d77bc39e3cd7effd189d2c220667e2ce2c9a96288264e23fc6070a3a7fc3802`. The earlier rc1 candidate is superseded and was not uploaded.

Package verification does not establish hosted activation. A read-only hosted check at 12:18:17 UTC confirmed health/readiness, password demo mode and all three application hashes still match `20261112-fiscal-synthetic-rc2`.

### Pre-upload identity correction — rc1/rc2 withdrawn

Hosted acceptance preparation found that the first v2 signed fixture reused the v1 XML UUID. The importer correctly refuses the same UUID with changed bytes, so a demo tenant containing v1 could not import that v2 fixture. Neither CRL rc1 nor rc2 was uploaded. Their package/smoke receipts above are historical and do not authorize deployment; the prepared rc2 uploader now refuses execution.

Before first release, the generator was corrected to set exactly one distinct direct invoice UUID before signing: `9ec7c81d-2d3f-4d8a-bc78-3f60e5a2974c`. All five v2 public artifacts and their pins were regenerated coherently. V1 artifact hashes stayed unchanged. A signature regression verifies both fixtures under their own policies and proves distinct UUIDs. Private keys remain only in generator memory.

The updated composed authenticated journey imports v1 first, retains the 409 refusal for changed content with its UUID, then successfully imports v2 with a different inbox ID before completing signature and GOOD/REVOKED evidence. It passed against isolated PostgreSQL 56432 in 13.68 seconds, with zero skips: `tmp/crl-integration-20261112/composed-api-v1-before-v2.log`. Independent cryptographic verification also passed: `tmp/full-acceptance-20261110/owned-crl-v2-oracle-rc3.json`.

Corrected fixture SHA-256 values: invoice `87d59982bad7f0915be129f44dfa33cf07c929019280d3519aad64c20182ee62`; GOOD CRL `d56b4c16ec1fe9637802fb8b4d8131e2ce21e72c8fccb908889e46e099128a65`; REVOKED CRL `86ba29be5a2c375654fdb88607d2206f5fe0953a19c7101c4ed853cc59adf0a0`.

The fresh corrected-fixture browser journey passed in 20.5 seconds (`tmp/full-acceptance-20261110/fiscal-revocation-rc3-browser.log`, exit 0). Its receipt and screenshots describe the distinct UUID and new hashes; the previous receipt is preserved as `local-fiscal-revocation-rc2-historical.json`. All owned fixture services stopped cleanly. The new identity test also passed after the pinned linter's `errors.Is(io.EOF)` correction; final scoped Go lint reports zero issues (`owned-crl-rc4-lint.log`). The started rc3 build was stopped before upload to include that test-source correction consistently.

### Final rc4 release — upload and activation history

`20261112-crl-completion-rc4` built successfully, passed independent archive/static-binary/hash checks, and rebuilt from its 2,281-entry source archive using Go 1.27.4. The isolated Linux smoke served health in 0.594 seconds with unavailable dependencies, served three SPAs, returned the expected uninitialized API 503, and exited on SIGTERM in 0.033 seconds. Receipts: `tmp/bioindex-deployment/crl-completion-rc4-panel-package-verification.json` and `crl-completion-rc4-manual-linux-smoke.json`.

Final binary: 50,491,552 bytes; SHA-256 `b60886a759e91eb201b23245de02df1be53ba040b1400e8fcd9672144450d1c5`. Source archive SHA-256: `e507ef3971911cb0ad21d03bf50880722baf62a4468173a47db3a1612093d64d`.

At 12:55:54 UTC, the exact binary was uploaded to the authorized site's `app/bin/server`, read back and hash-verified, set to mode 755, and installed while preserving the previous binary as `server.rollback-20261112-fiscal-synthetic-rc2`. The public directory was unchanged. Supplied deployment credentials were absent from both binary and source archive. Upload receipt: `tmp/bioindex-deployment/crl-completion-rc4-panel-upload-receipt.json`; logged command exit 0 in `owned-crl-rc4-upload`.

The 12:56:34 UTC read-only check found health/readiness healthy and password demo login enabled, but all three served app hashes still identified the previous `20261112-fiscal-synthetic-rc2` process. The new package was then staged and a panel restart was requested. Browser access reported `The browser access host is unavailable`; fresh native Chrome selection/activation was retried once and both attempts returned `failed to activate captured window`. No panel state was changed through UI automation. The user subsequently restarted the program.

After the user's restart, `check-crl-completion-rc4-staging.py` identified rc4 by all three served app hashes at 13:09:12 UTC. Health/readiness and demo password mode passed. Authenticated `check-crl-active-capability.py` passed at 13:09:27 UTC. The explicitly gated `tests/e2e/hosted-fiscal-revocation-optin.spec.ts` then **executed and passed**, one test in 26.7 seconds (27.9 seconds runner total), exit 0. It used one owned synthetic source through the actual hosted document/scanner path and verified both CRL outcomes, unchanged inbox trust/association/version, and payer read-only access with POST refusal. See [hosted acceptance](crl-active-acceptance-20261112.md) for exact evidence and limits. This closes the packet's activation and finite hosted acceptance gates.

## Boundaries retained

Synthetic CRL results describe a supplied test list at a fixed evaluation time. They do not promote a source to production `VALIDATED`, establish qualified certificate trust, execute the rejected official rules, create a payable or authorize payment. Production trust policy and authoritative source interpretation remain required inputs.

Full capacity targets, an independent penetration test and institutional UAT are not supplied by these finite tests. The load runner's serial session pacing and existing shared-IP authentication limits cannot establish the declared distributed population within its budget; no guard was bypassed and no stress load was sent to the demo host.

Automatic approval review rejected deletion of the generated temporary development files (`tmp/fiscal-revocation-py`, `tmp/fiscal-revocation-generate.py`, `tmp/fiscal-revocation-check.go`) as blocked by policy. They remain local and are outside the release archive. No alternate deletion mechanism was used.
