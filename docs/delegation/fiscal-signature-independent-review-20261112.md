# Independent S2 signature evidence review — 2026-11-12

## Scope and result

I independently reviewed `internal/fiscal/signature/signature.go`, `synthetic_policy.go`, `internal/fiscal/application/signature_evidence.go`, the signature HTTP handler, migration 000094, and the S1/S2 reports and focused test cases. This was a source review of the frozen RC2 tree; I did not rerun native tests or inspect production certificate material. I found no concrete blocker within the stated synthetic signature evidence boundary.

## Boundary checks

- The verifier accepts one namespace-qualified root `Invoice` and one XMLDSig signature at the UBL extension path. Its preflight admits a single empty-URI root reference, fixed enveloped and exclusive canonicalization transforms, RSA-SHA256/SHA256, one certificate, and bounded input/structure. The verifier uses only the explicit synthetic CA and pinned leaf fingerprint at the fixed policy time. `PASS` is assigned after the dependency validates the root; revocation remains `NOT_CHECKED` and trust remains `SYNTHETIC_TEST`.
- The evidence service requires a current backoffice fiscal read and current source disclosure for reads. Checks and stored idempotency receipt replay additionally require `fiscal.signature.verify` for the same persisted provider and an inbox row-version match. The check hashes opened bytes, then refreshes grants and source disclosure and compares the document hash, byte size, inbox source identity, and row version in the write transaction. A failed or incomplete engine result goes to a separate attempt row, not a completed PASS.
- Migration 000094 binds evidence and attempts to the tenant, inbox, and source hash, applies tenant RLS and append-only triggers, and constrains PASS to the pinned signer fingerprint and root Invoice coverage. The HTTP fixture and capability routes require the dedicated verify permission; the fixture is only available with the synthetic runtime enabled. Evidence does not alter inbox trust, review state, invoice links, or financial rows.

## Limits retained

This review does not establish production fiscal signature validity. The synthetic CA, fixed historical evaluation time, and absence of revocation and qualified-certificate checks are explicit policy limits. The verifier's context timeout cannot interrupt an already running synchronous XMLDSig dependency call; input bounds and the two-slot process gate limit that exposure. The reviewed application tests exercise stale versions, source and grant loss, forged result metadata, append-only storage, and runtime disable, but this review did not independently execute those tests.
