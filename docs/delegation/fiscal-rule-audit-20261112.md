# Public Schematron source admission audit — 2026-11-12

## Result

`internal/fiscal/ruleaudit` and `cmd/fiscal-rule-audit` provide an offline, bounded admission check for the exact GİB rule XML files and SchXslt 1.10.1 XSLT-only ZIP inventoried in [the source report](fiscal-public-rules-source-20261111.md). The audit does not compile or execute rules. It returns a deterministic JSON report and exit code 1 when the sources are rejected. It does not expose local paths in the report.

The unchanged official files are **rejected**. All four SHA-256 pins match and the source counts match: nine main patterns, 120 main rules, 202 main extensions, 130 common abstract rules, 296 common assertions, and 40 code-list variables. The report contains `missing_binding` once and `unpatterned_rule` nine times. The absent `queryBinding` has no reviewed authoritative interpretation. Nine `sch:rule` nodes are direct children of `sch:schema`; the probe showed SchXslt emitted only the 111 rules inside patterns. No normalization or implicit pattern is performed.

## Gate behavior

The audit checks exact SHA-256 bytes; source size, XML depth and node budgets; XML and ZIP decoding; the expected Schematron root and child structure; attributes, namespaces and all 14 reviewed prefix bindings; the two local fragment includes; unique abstract IDs and resolvable, acyclic extensions; assertion and variable structure; fixed source counts; and the presence of the SchXslt 2.0 SVRL pipeline entry. External includes, unsupported query binding, any unknown structure or changed artifact bytes reject. XML entities are never resolved, and ZIP entries are not extracted.

Run locally with:

```powershell
go run ./cmd/fiscal-rule-audit -main tmp/fiscal-public-standard/UBL-TR_Main_Schematron.xml -common tmp/fiscal-public-standard/UBL-TR_Common_Schematron.xml -codelist tmp/fiscal-public-standard/UBL-TR_Codelist.xml -compiler tmp/fiscal-public-standard/schxslt-1.10.1-xslt-only.zip
```

The package and CLI have no runtime validator integration. `Rules=UNAVAILABLE` remains the correct operational result. This gate does not establish the effective-date/profile contract, compiled rule coverage, XPath expression semantics, fixture correctness, execution limits, or a full Schematron PASS. A future compiler-output review must compare every emitted rule with the source and independent oracle fixtures after the schema-level rules and binding have an authoritative resolution.

## Verification

`go test ./internal/fiscal/ruleaudit ./cmd/fiscal-rule-audit` and `go vet ./internal/fiscal/ruleaudit ./cmd/fiscal-rule-audit` passed. Unit fixtures cover a synthetically complete source, changed bytes, omitted rule, external include, missing binding, top-level rule, unresolved and cyclic extension, changed namespace, malformed XML, and input budget. The official CLI invocation returned exit code 1 with the ten expected source issues.
