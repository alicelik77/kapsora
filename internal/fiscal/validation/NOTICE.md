# Embedded fiscal schema provenance and notices

The 14 files under `schema/` are unmodified, byte-for-byte members of the
[GİB UBL-TR 1.2.1 package](https://ebelge.gib.gov.tr/dosyalar/kilavuzlar/UBL-TR1.2.1_Paketi.zip)
(archive SHA-256 `cb583941b8a8a239c59902c6bc455c0f75d48f2bb81d7d3fbe1ae827f981f7db`).
The package includes the invoice XSD and its 13 reachable common-schema dependencies.
`manifest.go` records the SHA-256 of each exact file. The source files retain their
OASIS and W3C copyright/license notices where present. The GİB archive includes no
separate machine-readable redistribution license that we found. This note records
that provenance limitation; it does not establish an additional owner-approval
requirement or make a legal permission claim.

The Go validator is [`github.com/knroy/go-xml` v1.8.1](https://github.com/knroy/go-xml/tree/v1.8.1),
MIT License, copyright 2026 Komol Nath Roy. Its license requires that its copyright
and permission notice accompany copies or substantial portions. The complete notice
is retained in `LICENSE.go-xml.txt`. The Go module cache and `go.sum` hold the exact
selected version; release packaging must carry the applicable third-party notices.

The XML examples in `testdata/` are also byte-for-byte extracts from that GİB
archive. Tests remove only the instance `xsi:schemaLocation` hint in memory so the
local policy can assess the otherwise unchanged example against the fixed graph.
