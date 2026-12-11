# Synthetic CRL application integration — 12 November 2026

This packet connects the offline direct-CRL engine to the explicitly enabled synthetic fiscal demonstration. It does not establish production trust, fiscal validation, invoice creation, association, response or payment authority.

## Implementation

- Migration 000097 adds separate append-only `fiscal.revocation_evidence`, preserves exact admitted DER bytes with a 700 KiB database bound and SHA-256 constraint, ties each row to the exact tenant/inbox/source/policy signature evidence, and records versioned issuer/leaf/CRL identity, evaluation/freshness times, outcome and actor. It leaves historical `signature_evidence.revocation_outcome = NOT_CHECKED` unchanged.
- The v1 signature policy, constants and fixture remain intact. Exact v2 signed-source SHA-256 selects a new pinned public root, leaf, signed invoice and fixed historical evaluation time. The verifier still reports its unchanged v1 algorithm profile; the stored v2 synthetic policy version and hash identify the new trust fixture. Unknown/tampered sources retain the v1 rejection behavior and cannot become v2 PASS.
- The CRL service requires current successful v2 signature evidence ID, source disclosure, backoffice read and `fiscal.signature.verify` before work and before commit. It reopens and hashes the retained source bytes, then checks the server-owned issuer, leaf and clock. Only deterministic GOOD/REVOKED observations insert. Malformed, unsupported, expired, mismatched, unavailable and size failures have distinct HTTP codes. Repeated identical evidence reuses its row; a second CRL has a second row. GET shows bounded current source/policy history, 50 per page with UUID cursor.
- The authenticated API exposes explicit v2 signed invoice and good/revoked CRL downloads, policy metadata and `GET/POST /api/v1/fiscal/inbox/{inboxId}/revocation-verification`. POST accepts only signature evidence ID and bounded base64 DER, with current If-Match, CSRF and idempotency conventions. The OpenAPI Go and TypeScript types were regenerated.

## Local verification

Native tests used disposable databases on isolated PostgreSQL `127.0.0.1:56432`, never hosted services. The file-backed application run passed 5 top-level tests, 2 subtests, zero failures/skips in 140.923 s: `tmp/crl-integration-20261112/application-native.log` and `.exit` (0). It includes the existing v1 signature regression and new CRL service tests covering GOOD/REVOKED, both history rows, duplicate and concurrent reuse, foreign signature ID, stale version, hidden source, malformed CRL, runtime disabled, immutable exact bytes and before/after tenant financial fingerprints. The composed authenticated router test passed in 19.139 s through document upload, scanning, fiscal import, v2 signature check, both CRL checks, idempotency replay, malformed/oversized and client-issuer body refusals, read-only actor, revoked source grant and revoked verify grant, with unchanged trust status and financial fingerprint. The oversized response also proves `Cache-Control: no-store`. Its final file-backed result is `tmp/crl-integration-20261112/composed-api.log` and `.exit` (0).

Scoped `go vet` passed for signature, revocation, fiscal application/transport and API packages. OpenAPI Go and TypeScript generation passed. `git diff --check` reported no changed tracked-file whitespace errors in the owned paths.

The offline engine owner independently reviewed application authority, source binding, FK identity, replay and metadata paths after fixes and reported no remaining concrete blocker. A local browser journey and any hosted acceptance remain separate receipts.

## Same-tenant v1-before-v2 correction

The regenerated v2 signed invoice carries a distinct fixed XML UUID `9EC7C81D-2D3F-4D8A-BC78-3F60E5A2974C` and pinned SHA-256 `87d59982bad7f0915be129f44dfa33cf07c929019280d3519aad64c20182ee62`. The composed authenticated test now imports the historical v1 source first, confirms a changed v1 source with the same XML UUID still returns 409, then imports v2 in the same tenant and asserts different XML UUID and inbox ID before the PASS/PASS signature and GOOD/REVOKED CRL journey. This leaves the production duplicate-source rule unchanged.

The actual isolated PostgreSQL `127.0.0.1:56432` rerun passed with zero skips/failures in 14.047 s: `tmp/crl-integration-20261112/composed-api-v1-before-v2.log` and `.exit` (0). No hosted source was uploaded or changed in this packet.
