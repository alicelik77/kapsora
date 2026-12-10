# M8 public Schematron execution probe — 2026-11-12

## Verdict

**Do not issue a full GİB Schematron PASS from the published rule XML as it stands.** A pure Go engine can compile and execute the SchXslt-generated stylesheet on both bare invoices and GİB envelopes, and a bounded fixture matrix agrees with SaxonC. However, the official main Schematron XML has **nine `sch:rule` elements directly under `sch:schema`**, outside any `sch:pattern`. They are excluded by SchXslt 1.10.1, including the `//cbc:IssueDate` rule that extends `TimeCheck`. The generated stylesheet contains no `xs:date(current-date())` assertion. A future-dated invoice did not gain a rule failure. This is a demonstrated **silent rule omission**, not an engine feature we can mark as a full pass. Keep `Rules=UNAVAILABLE`; the XSD checkpoint remains isolated. No runtime, validation-package, module or database changes were made in this probe.

The separate [official GİB e-Fatura package](https://ebelge.gib.gov.tr/dosyalar/kilavuzlar/e-FaturaPaketi.zip) is publicly available; missing public source is no longer the blocker. Its downloaded ZIP SHA-256 is `e0fd9136cadbb79bd29f286c7ff80c6f2202ce1a0354338d0bf0739dd88dc29e` (678,554 bytes). The exact rule files are pinned in the [source inventory](fiscal-public-rules-source-20261111.md). `History.txt` ends with a dated `20260701` section; it is a change log, not an independently established effective-date/profile contract.

## Structural source audit

The main file has nine patterns, 120 rules and 202 `sch:extends`. Of those rules, **111 are within a pattern and nine are immediate children of the schema**. The nine top-level contexts and abstract targets are:

| Context | Abstract rule |
| --- | --- |
| `//cbc:IdentificationCode` | `CountryCodeCheck` |
| `//cbc:SourceCurrencyCode` | `GeneralCurrencyCodeCheck` |
| `//cbc:TargetCurrencyCode` | `GeneralCurrencyCodeCheck` |
| `//cbc:CurrencyCode` | `GeneralCurrencyCodeCheck` |
| `//@currencyID` | `GeneralCurrencyIDCheck` |
| `//@unitCode` | `GeneralUnitCodeCheck` |
| `//cbc:ChannelCode` | `GeneralChannelCodeCheck` |
| `//cbc:IssueDate` | `TimeCheck` |
| `//@mimeCode` | `MimeCodeCheck` |

The [Schematron schema's Relax NG grammar](https://github.com/Schematron/schema/blob/main/schematron.rnc) places `rule*` inside `pattern`, while the schema permits patterns, phases, variables and includes but no direct `rule`. SchXslt's [`active-patterns`/compile pipeline](https://codeberg.org/SchXslt/schxslt/releases/tag/v1.10.1) selects patterns; it does not attach those nine rules to an implied pattern. The GİB main XML has no `queryBinding` attribute and no phase. Its fragment includes are `UBL-TR_Codelist.xml#codes` and `UBL-TR_Common_Schematron.xml#abstracts`. The common file has 130 abstract rules and 296 assertions; it uses XPath 2+ functions and types such as `matches`, `exists`, `xs:date`, and `current-date`. The code-list file defines 40 variables. The source has no `sch:report`, assertion `role`, or assertion `flag` values. No subset of these counts is accepted as a complete verdict.

## Compiler and engine evidence

Downloaded the [SchXslt 1.10.1 XSLT-only release ZIP](https://codeberg.org/SchXslt/schxslt/releases/download/v1.10.1/schxslt-1.10.1-xslt-only.zip) outside the repository: 27,285 bytes; SHA-256 `e141fabd4804a0ea527945dc7253dd38f9ef8957d9b219b94e13d16859cff7f0`. Its included `LICENSE` is MIT, copyright 2018–2021 David Maus. The ZIP contains XSLT 1.0 and 2.0 compiler pipelines; no Java component was run or introduced into production. Temporary probe sources and generated XSLT are under `tmp/fiscal-rules-probe/`. The GİB rule files were extracted byte-for-byte, including their original fragment references.

Using `github.com/knroy/go-xml@v1.8.1` and SchXslt's `2.0/pipeline-for-svrl.xsl`, the Go XSLT processor resolved both `#codes` and `#abstracts`, expanded patterns and abstract rules, and emitted a 578 KB XSLT 3.0 stylesheet. It then compiled and executed that stylesheet. The compilation-time resolver was limited to the two extracted temporary directories. Runtime transform had `Documents=nil`, so source XML could not trigger a file/network document read. The generated sheet does contain an optional `document($schxslt.validate.initial-document-uri)` path; a production wrapper must never expose that parameter or a document resolver. This was a temporary development probe, not a safe runtime wrapper.

**Query binding needs explicit handling.** SchXslt's 2.0 compiler defaults `schxslt.compile.default-query-binding` to `xslt`, which it rejects; SaxonC-HE 12.10.1 correctly terminated with `E0002` on the unmodified main source. In the same case, go-xml's compiler transform continued and emitted XSLT 3.0, despite the compiler's terminating `xsl:message`. This is a concrete cross-engine error-handling difference. Explicitly passing `schxslt.compile.default-query-binding=xslt3` made both compilers produce executable stylesheets. That is a **chosen interpretation** of a source missing `queryBinding`, not an authoritative GİB declaration; a production build must reject an absent/unsupported binding unless this mapping is explicitly reviewed and pinned. The two generated stylesheets have processor-specific generated template identifiers and metadata, so their bytes differ; their evaluated SVRL events agreed on the cases below. Silent compiler continuation cannot be used as feature support.

## Fixture and oracle matrix

The Go-generated stylesheet was executed with go-xml, and the same stylesheet with [SaxonC-HE 12.10.1](https://www.saxonica.com/html/products/latest.html) as a development-only independent XSLT oracle. For all four examples below, the ordered `svrl:fired-rule` and `svrl:failed-assert` events, including test, location, context and assertion text, were equal across engines; dynamic metadata timestamps and serialization prefixes were excluded. SaxonC also compiled the GİB rules with the explicit binding, and its generated stylesheet executed in Go with the same 49 events for the basic envelope. This agreement applies **only to the rules that SchXslt emitted**.

| Official GİB example | SHA-256 | Go/Saxon failed assertions | Fired rules |
| --- | --- | ---: | ---: |
| `1_TEMEL_FATURA.xml` | `083e4b117e6bc529215b343551fb6fa67e612bea6fb185ab320129bcd44945a8` | 5 / 5 | 28 / 28 |
| `1_TEMEL_FATURA_ZARF.xml` | `8e286cd5897cbab185af2c5530e066ce5064596b4bd6f1cd58f29bac288059d1` | 6 / 6 | 43 / 43 |
| `2_TICARI_FATURA_ZARF.xml` | `f121171c37ea43c61df4a665873f638c373f4da55c0509594d3043e1958a61f7` | 5 / 5 | 43 / 43 |
| `7_TEMEL_FATURA_IADE_ZARF.xml` | `6d2ec7c2ffdee0b5170ad9e7cc8d85ed0f57dde17336f2f8bb67dff4124de9bd` | 6 / 6 | 43 / 43 |

These official sample failures are expected observations under the 2026 rule package, not valid-pass fixtures. Envelope input activates 15 additional fired rules versus the basic bare invoice and produces an additional `sh:TypeVersion = '1.2'` failure. A raw Invoice pass cannot stand for an envelope pass. The rule file's `Açıklamalar.txt` (2017-04-28) describes the `type` parameter: empty/`efatura` use e-Fatura behavior, while `earchive` changes the ProfileID check. The test used the e-Fatura default; an e-Arşiv branch needs its own fixture and explicit routing.

A copy of the basic envelope with its first `cbc:IssueDate` changed to `2099-06-19` produced the same failed-assert tests as the original, in both engines. The official common `TimeCheck` contains `xs:date(.) le xs:date(current-date())`, but that expression is **absent** from the generated stylesheet because the nine general rules were omitted. Changing the first document currency to `ZZZ` likewise did not change the failure set in this small probe; other invoice rules may still check currency in different contexts, so that observation alone is not a proof about every currency rule. `current-date()` has a second reproducibility concern if the source is corrected: `go-xml` exposes `TransformOptions.Now` and `ImplicitTimezone`, whose default is UTC. A future authoritative implementation must pin evaluation time/timezone, persist that evidence, and test the midnight boundary. No date-rule coverage is claimed from this probe.

## Resource observation and safe next checkpoint

Under an isolated local WSL `systemd-run` cgroup with `MemoryMax=536870912`, `MemorySwapMax=0`, `CPUQuota=100%`, and `TasksMax=256`, a static Linux/amd64 `CGO_ENABLED=0` Go probe compiled the generated stylesheet and evaluated the 106 KB official basic envelope with result `success`, **31,674,368 bytes peak memory**. A synthetic 500-line invoice of 568,430 bytes ran under the same limits with **71,258,112 bytes peak memory**; the probe's 20,000-node parser limit rejected a 700-line derivative before rules ran. These figures show bounded feasibility on the tested inputs only. The probe's transform used `MaxDepth=128` and `MaxItems=100000`, but no production admission gate, output-node/byte cap, full worst-case corpus or cancellation guarantee has been established.

The next safe checkpoint is a **fail-closed rule compiler audit**, with a reviewed authoritative answer for the nine schema-level rules and the missing query-binding declaration. Pin exact GİB and compiler bytes and reject any unsupported location, include, phase, abstract extension, namespace, expression, unpatterned rule or emitted-rule-count mismatch. Compare the complete compiled rule set and deliberate pass/fail fixtures against an independent oracle, with explicit envelope/Invoice document kind, `type`, clock and timezone. Compile offline and embed a reviewed stylesheet only after that audit; at runtime use no document/file/network resolver, no caller-controlled parameters, bounded input/SVRL output/concurrency, and synchronous cancellation. Until then return generic `Rules=UNAVAILABLE` without treating omitted assertions as successful. This is a source/semantic gate, **not a provider-access gate**.
