# Synthetic signature evidence checkpoint S2 — 2026-11-12

The isolated verifier from S1 is now connected to a separate, append-only evidence service and a synthetic-only HTTP contract. The application does not change invoice association, trust status, rules, response state, or money. Main router/runtime wiring and UI remain owned by the coordinating agents.

## Authority and provenance

- The fixed synthetic policy has an explicit root, allowed leaf fingerprint, historical evaluation instant, and a SHA-256 identity including the immutable public reference fixture key and hash. This is a controlled demonstration time, not current real trust.
- Each completed row contains the exact inbox source hash, engine and policy versions, policy hash, public fixture key/hash, root and allowed signer hashes, evaluation instant, covered element and separate integrity, signer, revocation, and trust-domain outcomes. Revocation is always `NOT_CHECKED`; trust domain is `SYNTHETIC_TEST`.
- `GET` evidence requires current backoffice fiscal read and retained-source disclosure. `POST`, stored idempotency receipt replay, capability, and fixture download additionally require the dedicated `fiscal.signature.verify` grant. POST and replay bind `If-Match` to the inbox row version. The verifier checks source bytes against the persisted hash and repeats current provider/source/grant checks before saving. A read-only checker can inspect saved evidence without gaining verification authority.
- Completed evidence is unique per tenant, inbox, source hash, policy hash, engine, policy version, and evaluation instant. Incomplete/resource failures are attempts, never completed verdicts. Database RLS and append-only triggers prevent cross-tenant read or historical mutation. Audit details contain component outcome and policy version only.

## Gate results

With Go 1.27.4 and local native PostgreSQL 56432, `go test ./internal/fiscal/application -run '^TestSignatureEvidence' -count=1` passed after migration 000094. Regressions include the independently signed fixture and tampered source, immutable PASS reuse, unchanged inbox trust and invoice link, forged result metadata, unavailable engine, stale ETag and replay, source/grant loss during verification, read-only checker access and denied POST, hidden source, RLS, append-only storage, and disabled runtime. `go test ./internal/fiscal/signature ./internal/fiscal/transport/http -count=1`, `go vet` for all three packages, and `git diff --check` passed.

The signed public fixture is downloadable only when the explicit synthetic runtime is enabled. It must pass through normal document upload and inbox import; this service does not auto-import it. The engine remains deliberately narrow and offline, with no production trust roots or revocation check. Its two-second context checks cannot preempt an in-progress dependency call; process-level resource proof and other S1 limits are recorded in the S1 report.
