# Signature dependency and fixture notices

The isolated verifier uses `github.com/russellhaering/goxmldsig` v1.6.1 (Apache License 2.0), `github.com/beevik/etree` v1.7.0 (BSD 2-Clause license), and `github.com/jonboulle/clockwork` v0.5.0 (Apache License 2.0). Exact license texts are included in `licenses/`. Their copyright and license notices must accompany redistributed copies as their license texts require. The exact module versions and sums are in `go.mod` and `go.sum`.

The synthetic test invoice derives from the official GİB UBL-TR basic example; its source provenance and unresolved archive redistribution question are recorded in `internal/fiscal/validation/NOTICE.md`. Public synthetic test certificates are fixtures, not a production root store. No private signing key is embedded in this package.
