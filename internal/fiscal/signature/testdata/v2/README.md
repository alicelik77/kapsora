# Synthetic signature and CRL fixture, version 2

These public artifacts form one disposable test issuer, signer and invoice. They
are not production trust roots or real fiscal documents. The test evaluation
instant is **2026-11-12T12:00:00Z**. The two CRLs deliberately give different
observations for that signer; neither is an authoritative production status.

- `signed_invoice.xml`: signed UBL invoice, SHA-256
`87d59982bad7f0915be129f44dfa33cf07c929019280d3519aad64c20182ee62`.
- `root.cert.txt`, `leaf.cert.txt`: public PEM certificates. No private key is
  required to verify these artifacts and none is included.
- `good.crl.der`: complete direct CRL without the signer serial, SHA-256
`d56b4c16ec1fe9637802fb8b4d8131e2ce21e72c8fccb908889e46e099128a65`.
- `revoked.crl.der`: complete direct CRL containing the signer serial, SHA-256
`86ba29be5a2c375654fdb88607d2206f5fe0953a19c7101c4ed853cc59adf0a0`.

The Go revocation package tests verify the artifact hashes, the invoice signature
and both CRL outcomes. An independent development check using Python `lxml` and
`cryptography` also verified the canonical reference digest, SignedInfo signature,
issuer signature, CRL signatures, validity intervals and serial membership. Its
current receipt is `tmp/full-acceptance-20261110/owned-crl-v2-oracle-rc3.json`.

Before first activation, the v2 invoice UUID was corrected to
`9EC7C81D-2D3F-4D8A-BC78-3F60E5A2974C` so it can coexist with the
already-present v1 invoice in one tenant. This correction supersedes the
unpublished rc1/rc2 v2 bytes. Earlier local receipts refer to those previous
bytes and remain historical records; they are not evidence for this specimen.

After activation, do not replace these bytes in place. New test certificates or
documents require a new fixture identity and policy hash so immutable evidence
remains reproducible. Version 1 fixtures and their historical evidence remain
separate.
