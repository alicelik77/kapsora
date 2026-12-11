# S1 XML signature feasibility probe — 2026-11-12

## Candidate and result

An isolated temporary module outside the repository tested `github.com/russellhaering/goxmldsig` **v1.6.1**, Go module checksum `h1:SB7R5ttvrGIDB2juJAK/i7DQ2Ivr7agG+ohfNJjwyYU=`. The tagged library is pure Go and [Apache-2.0 licensed](https://github.com/russellhaering/goxmldsig/blob/v1.6.1/LICENSE). Its direct module dependencies are `github.com/beevik/etree v1.7.0`, `github.com/jonboulle/clockwork v0.5.0`, and test dependency `github.com/stretchr/testify v1.11.1`. The [2026 signature bypass advisory](https://github.com/advisories/GHSA-479m-364c-43vc) affects versions through v1.5.0 and lists v1.6.0 as patched. No repository dependency changed in this probe.

Python SignXML 5.2.0 independently signed a synthetic invoice derived from the official UBL-TR basic example, using a generated test root and leaf certificate, RSA-SHA256, SHA-256 digest, an empty same-document `Reference URI`, enveloped-signature transform and Exclusive XML Canonicalization 1.0. The signature was placed in `ext:ExtensionContent`. SignXML verified the resulting 8,288-byte document, `goxmldsig` v1.6.1 verified the same serialized bytes, and libxml2 validated it against the fixed local invoice XSD. Private keys and certificates are disposable files under the operating system temporary directory; they are not runtime trust configuration.

Both independent SignXML and `goxmldsig` rejected changed invoice content, an external reference URI, and an unknown signature method. These are development probes, not the full S1 adversarial gate.

## Required wrapper policy

[XML Signature Core](https://www.w3.org/TR/xmldsig-core1/) requires both reference digest validation and cryptographic validation of canonicalized `SignedInfo`. [W3C best practices](https://www.w3.org/TR/xmldsig-bestpractices/) require the application to check what was signed. The candidate library validates a passed element and returns the verified element, but its v1.6.1 `verifyCertificate` accepts only an exact certificate present in its store and checks that certificate's time window. It does **not** build a root-to-leaf chain or enforce signer identity, key usage, revocation, or the application's single-root/single-reference policy. It also validates one matching `SignedInfo` reference; a wrapper must reject multiple references rather than assume they were all checked.

A safe narrow experiment must preflight the exact raw bytes, require a single document root `{urn:oasis:names:specification:ubl:schema:xsd:Invoice-2}Invoice`, one XMLDSig signature in the permitted extension location, one `Reference URI=""`, exact enveloped and Exclusive C14N transforms, RSA-SHA256 and SHA-256 only, no DTD/external URI/duplicate or ambiguous ID, and bounded bytes, depth, nodes, attributes, certificate count/size and concurrent calls. The wrapper must parse the one leaf certificate from `KeyInfo`, verify it with Go `crypto/x509.Verify` against explicit public roots at a controlled time, enforce digital-signature key usage and an allowed signer fingerprint, then pass that verified leaf as the candidate library's exact certificate store entry. A `KeyInfo` certificate never creates its own trust root. Revocation stays `NOT_CHECKED`/`UNAVAILABLE` until a separate evidenced mechanism exists. `SYNTHETIC_TEST` is the only configured trust domain in this probe.

No handwritten canonicalization is proposed. The candidate's C14N implementation still needs negative and cross-engine tests across the exact accepted profile. The pinned existing `go-xml` dependency has a C14N package, but no complete XMLDSig verifier, and its prior XSD root-typing false pass is not evidence of signature correctness.

## Current gate

The candidate is technically plausible for a **narrow synthetic** S1 verifier. The full gate is still open: duplicate IDs, wrapping, multiple signatures/references, certificate chain/time/usage, changed digest/signature, unsupported transform/canonicalization, adversarial bounds and enforced memory/CPU must pass. No signature evidence, runtime integration, fiscal trust, or revocation verdict is established.
