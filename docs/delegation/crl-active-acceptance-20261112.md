# CRL release: active hosted acceptance — 12 November 2026

**`20261112-crl-completion-rc4` is active on https://bioindex.net. Its finite hosted CRL acceptance passed. No restart is pending.**

At 13:09:12 UTC, health and readiness passed, password-based demo login remained enabled, and the downloaded JavaScript/CSS hashes for backoffice, provider and member all matched the uploaded release. Receipt: `tmp/bioindex-deployment/crl-completion-rc4-staging-live-check.json`.

Authenticated capability verification then passed at 13:09:27 UTC: the server explicitly reports synthetic mode, the corrected v2 invoice hash matches, and all three fixture downloads match their expected hashes and use `Cache-Control: no-store`. Receipt: `tmp/bioindex-deployment/crl-completion-rc4-active-capability.json`.

The real Chromium/API journey passed in 26.7 seconds (runner total 27.9 seconds, one test, zero skips, exit 0): `tmp/full-acceptance-20261110/crl-rc4-hosted-acceptance.log` and `.exit`. Evidence: `tmp/full-acceptance-20261110/hosted-fiscal-revocation.json`, stage `complete`.

## Executed hosted journey

- Financial reviewer downloaded the exact corrected v2 synthetic XML and uploaded it through the normal document UI. The test waited for the deployed scanner to return `CLEAN`; no database fixture promotion was used.
- The document was imported into the existing demo tenant, which already contains the earlier v1 example. Signature integrity and the synthetic signer policy returned `PASS`; the separate historical signature observation retained `revocation=NOT_CHECKED`.
- The user explicitly selected each supplied CRL and submitted it through the UI. Separate `GOOD` and `REVOKED` evidence rows were read back with exact hashes and the expected signature-evidence binding.
- The inbox remained `PARSED_UNVERIFIED`, unassociated with an invoice, and at its original row version. No financial-write requests were observed on the tested browser page; the script made no invoice/payment commands. This is not a whole-database financial fingerprint claim.
- The payer account could read the evidence, had no file input, and its direct verification POST returned 403.

Owned synthetic identifiers: run `HOSTED_CRL_2c4ff7be-3eca-4760-b8e3-a559744f280e`; document `01a1cfe1-0398-744d-9ec1-04c0d47e0530`; inbox `01a1cfe1-223b-7445-a67e-6f996bb1373f`; signature evidence `01a1cfe1-27ca-79ae-9347-4793ce76988a`. These records are retained as test evidence. No real email was sent.

## Scope

This closes activation and the hosted journey for the [owned completion packet](owned-completion-verification-20261112.md), whose local checks include 192 files / 1,426 passing web tests, native authority tests, independent cryptographic verification, package readback, and extracted-source rebuild. It does not reclassify all older acceptance runs as tests of this release.

CRL observations use supplied synthetic lists at a fixed evaluation time. Official fiscal rules remain unavailable where the source admission audit rejects the official package. Production trust policy, institutional UAT, independent penetration testing and formal capacity acceptance retain their stated external gates. Accounting/external integrations, live MEDIGAP, backup and M11 remain excluded. No production fiscal `VALIDATED` or payment authorization is asserted.
