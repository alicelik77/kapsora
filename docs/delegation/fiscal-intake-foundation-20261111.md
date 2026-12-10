# M8 internal fiscal intake foundation — 2026-11-11

This is the historical parser-foundation checkpoint. The later [fiscal review inbox](fiscal-inbox-verification.md) adds migration, API, UI and runtime composition; statements below about their absence describe the original foundation, not the current workspace. The review inbox still does not establish full schema/signature validation.

## Scope and result

`internal/fiscal/intake` is an isolated, provider-neutral **read-only metadata parser** for one raw UBL Invoice XML document. It returns `PARSED`, a SHA-256 digest of the exact raw bytes, invoice ID/UUID/date/profile/type/currency, exact payable decimal text and its currency attribute, party identification values with their schemes, and selected document references. It does not create a Kapsora invoice, payables, workflow item, application response, transmission, or vendor connection. There is no API, migration, UI, or runtime wiring.

The parser demands the UBL Invoice root namespace and exact CBC/CAC element namespaces and paths. It rejects duplicate attributes by expanded XML name on every element, including competing `currencyID`, `schemeID`, or namespace bindings; duplicate top-level critical fields and supplier, customer, or monetary containers; malformed XML, directives including DOCTYPE, nested scalar content, and unsupported decimals/dates. Configurable defaults cap raw bytes (2 MiB), XML depth (64), element count (10,000), CR/LF line breaks (50,000; CRLF is counted conservatively twice), captured scalar bytes (4,096), references (64), and party IDs per side (32). These are local resource bounds, **not GİB limits**. Failures are generic and do not echo raw XML or party values. It uses only the Go standard library; no native XML library, external process, or network operation is introduced.

## Source pin

Official [GİB e-Fatura technical index](https://ebelge.gib.gov.tr/efaturamevzuat.html), accessed 2026-11-11, lists the [UBL-TR1.2.1 package](https://ebelge.gib.gov.tr/dosyalar/kilavuzlar/UBL-TR1.2.1_Paketi.zip) and [e-Fatura Uygulaması Entegrasyon Kılavuzu v1.10](https://ebelge.gib.gov.tr/dosyalar/kilavuzlar/e-FaturaUygulamasiEntegrasyonKilavuzu-v1.10.pdf). Downloaded artifacts were inspected outside the repository and are **not vendored**:

| Artifact | Version / observed content | SHA-256 |
| --- | --- | --- |
| `UBL-TR1.2.1_Paketi.zip` | UBLTR 1.2.1; `xml/TemelFaturaOrnegi.xml` supplied the field layout | `CB583941B8A8A239C59902C6BC455C0F75D48F2BB81D7D3FBE1AE827F981F7DB` |
| `e-FaturaUygulamasiEntegrasyonKilavuzu-v1.10.pdf` | v1.10, June 2018, 22 pages | `77F8D7348EA135678A352E87C52FD50E35C03883A32E41C26B0242C28B0625FA` |

The package's sample establishes `Invoice-2`, `CommonBasicComponents-2`, and `CommonAggregateComponents-2` namespace paths for the extracted fields. The test invoice keeps that structure but uses synthetic values. The guide describes e-Fatura message exchange, sender/receiver roles, and separate schema/Schematron and signature concerns; this parser does not implement those concerns.

## Verification and gates

`CGO_ENABLED=0 go test ./internal/fiscal/intake -count=1` and `go vet ./internal/fiscal/intake` pass. Tests cover synthetic positive extraction and raw hash, exact decimal preservation, wrong root/basic namespaces, duplicate critical values/party container, duplicate unqualified and alias-expanded attributes, duplicate namespace binding, nested scalar spoofing, DOCTYPE, malformed XML, invalid date, exponent decimal, multiple roots, and each configured resource cap.

This foundation does **not** complete M8 or a new customer fiscal workflow. Before any trusted intake or fiscal action, the project still needs a reviewed full UBL-TR XSD/Schematron and signature trust pipeline, vendor contract and test environment, inbox provenance and idempotency, tenant authorization and storage controls, response lifecycle and eight-day SLA implementation, and customer-specific invoice matching/template acceptance. No Nettefatura API shape, credentials, or live MEDIGAP values were assumed.
