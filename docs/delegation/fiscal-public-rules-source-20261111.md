# Public fiscal rule artifacts — source discovery

Root inspected the separate **e-Fatura Paketi** linked from the [GİB technical index](https://ebelge.gib.gov.tr/efaturamevzuat.html) on 2026-11-11. The absence of Schematron in `UBL-TR1.2.1_Paketi.zip` is not an external-source blocker: the same index separately publishes the rule package.

Source: [official e-Fatura package](https://ebelge.gib.gov.tr/dosyalar/kilavuzlar/e-FaturaPaketi.zip). Downloaded bytes: 678,554; ZIP entries: 71; SHA-256 `e0fd9136cadbb79bd29f286c7ff80c6f2202ce1a0354338d0bf0739dd88dc29e`. Local investigation artifacts are under `tmp/fiscal-public-standard/`; no executable from the archive was run and no runtime validator was enabled.

| Rule file in `e-FaturaPaketi/schematron/` | Bytes | SHA-256 |
| --- | ---: | --- |
| `UBL-TR_Codelist.xml` | 32,245 | `60aa2e531c21f99b522a2b72872f07bedebc57e00b0a1a6816a74dcd50100292` |
| `UBL-TR_Common_Schematron.xml` | 104,644 | `44daa43d9c13bbf02c55db104c7199138779d329ab74d2c4b2ed751742dea8a4` |
| `UBL-TR_Main_Schematron.xml` | 26,939 | `a0a2794374108a3ebd4e472c748629d5e398ea9f63e67d3330fc1673999a4dab` |

The main file uses the ISO Schematron namespace and includes the code-list `#codes` and common-rule `#abstracts` fragments. Inventory found 9 main patterns, 120 main rules and 202 extensions; the common file contains 130 rules and 296 assertions. Code-list variables, namespace bindings, abstract rule expansion, XPath functions including `matches`, `xs:date` and `current-date`, and envelope-dependent variables need exact-version engine coverage. A simplistic subset evaluator must not report a complete pass.

These counts come from parsing the downloaded XML, not from third-party documentation. `official-package-inventory.json` and `schematron-feature-inventory.json` retain hashes and the observed structure. This establishes an available public input, not effective-date/profile applicability, executed-rule correctness, signature trust or production acceptance. Runtime `Rules=UNAVAILABLE` remains accurate until compilation, resource limits, independent-oracle cases and authority-bound persistence are implemented and reviewed. Continue owned rule-engine feasibility work; do not describe provider credentials as necessary merely to obtain these public files.
