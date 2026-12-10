# MEDIGAP completion delivery plan — 2026-11-11

Planning owner: Astra (`gpt-6-astra`). Substantial implementation and complex review: Sol (`gpt-6-sol`). Routine evidence reconciliation and documentation: Luna (`gpt-6-luna`). This plan authorizes no external communication and introduces no live MEDIGAP connector, accounting integration or backup work.

## Baseline and evidence rules

The accepted revision 1.9, 47-page PDF remains the project baseline until the user changes it. Its recorded SHA-256 is `259a252fabc218367443e34acc0b92ad8063f4ead573d8615797af49348df1d0`; source location is `C:\Users\alice\Downloads\MEDIGAP_ST_KK.pdf`. The [atomic catalogue](../pilots/isbank-rule-catalogue.md) supplies page-level source facts. Do not reopen PDF-currentness approval as a prerequisite to implementing these facts. Generic configurable product behavior is required; bank identity, codes, fees and lifecycle meanings must not be hardcoded.

The October catalogue is an inventory, not today's missing-feature list. [Customer-test validation](../delegation/customer-test-validation-20261111.md) closes the finite A01–A18 acceptance set in its stated environments. It already establishes named outpatient/inpatient, review/correction, invoice, payment, reconciliation, scope and onboarding behaviors. It does not establish all MEDIGAP rows. Preserve its native-versus-hosted and read-versus-write boundaries.

Current source inspection confirms these starting points:

- `internal/benefit/eligibility/service.go` accepts `ServiceDate`, resolves dated enrollment/plan context and persists an audited evaluation. It has an injectable clock and no identified historical query-window consumer. Admission backdating is a separate policy family.
- `internal/health/domain/medicalreport.go` and `application/reportports.go` provide generic type/subtype, physician, validity, clinical summary, report service lines, immutable decided versions and review lifecycle. No structured IVF fields, speech-selection contract, external report-number or preparation-type fields were identified in the inspected report paths.
- `internal/health/domain/inpatientstay.go` has a surgery segment, which is not operator/anesthetist/operating-room fee or HUV calculation metadata. No barcode/HUV consumer was found in the inspected health/catalog paths. Inspect `internal/claim` before designing claim-line additions.
- `internal/document` already provides scoped, scan-gated objects and canonical-byte deduplication. That is not a canonical provision-form renderer, recipient signature record or form reprint lifecycle.
- `internal/billing/application/monthly_count_threshold_review_test.go` already exercises the actual 49/50 source-invoice threshold; generic monthly-count configuration/proofs are established by the catalogue and current billing/policy files. Do not rewrite this engine because the bank-specific interpretation is unresolved.

These observations are bounded source review, not executed acceptance tests. Each implementer must inspect current files and the relevant tests before changing them.

## Dispatch and shared-file ownership

Start P1 and P2 independently now. With four total agent slots, root plus Astra leaves two Sol implementation slots; when planning completes, reuse the free slot for P3. Do not spawn agents solely to occupy slots. P4 follows P2 if their health/report/shared contract files overlap. P5 can run in the policy slot after P1. P6 is final reconciliation and gap closure, not a reason to delay P1/P2.

Root coordinates `api/openapi/kapsora-v1.yaml`, generated OpenAPI/SQL clients, `cmd/api/main.go`, common router files and shared mocks. Either root performs those changes from agent-provided exact patches or explicitly hands exclusive ownership to one agent at a time. Allocate unique new migration numbers from the actual latest migration; never renumber existing dirty migrations. Agents may own their package-specific migrations and SQL queries after allocation. Do not run competing generators. The workspace is extensively dirty: preserve unrelated edits/deletions, no broad reset, checkout or cleanup.

Coordinator reservations after current `000076_member_invitation`: `000077` eligibility if needed, `000078` report metadata/schema, `000079` provision artifact if needed. Confirm no concurrent reservation before creating another migration. These are ownership reservations, not instructions to add unnecessary tables.

| Package | Priority / owner | Exclusive main ownership | Dependencies |
|---|---|---|---|
| P1 Historical eligibility | P0 / Sol A | benefit eligibility and transport; new eligibility-window policy files; eligibility client/provider pane | None; shared policy registry edits coordinated |
| P2 Report details | P0 / Sol B | health report domain/application/repository/transport; medicalreport client; provider and reviewer report pages | None |
| P3 Provision artifact | P0 / Sol C when slot frees | new authorization/provision artifact module; document integration; scoped request/authorization UI actions | Existing request/stay IDs; coordinate shared health files with P2 |
| P4 Device and surgery metadata | P1 / Sol | catalog and claim line metadata/pricing; claim/provider item editors | P2 completes shared health contracts or ownership is split explicitly |
| P5 Monthly exception profile | P1 / Sol | existing monthly-count policy configuration, acceptance and admin UI | P1 releases policy registry/shared admin ownership |
| P6 Catalogue closure and workflow gaps | P1 / Luna inventory, Sol fixes/review | new completion crosswalk and package evidence; targeted remaining files by assignment | Inspect immediately if slot allows; final status after P1–P5 |

## P1 — historical entitlement query window

Covers MED-ELIG-002; check MED-ELIG-001 and APP-001 handoff while integrating. Add a versioned, tenant/payer/program-scoped query-window rule and use it in the authoritative eligibility command before creating entitlement accounts or balance effects; a rejected query is retained as an audited evaluation with policy provenance. Reuse existing policy provenance/effective-selection patterns without conflating it with inpatient admission policy. Preserve behavior for scopes without an activated query rule. The baseline profile carries a 10-calendar-day lookback and its PDF p. 5 source. Inclusive D-10, tenant-local date comparison and the policy effective-date basis are explicit product mapping decisions recorded with the profile. Do not import the inpatient no-future rule as an eligibility PDF fact; future behavior must remain an explicitly configured independent choice.

Deliver API error/outcome contract, persisted policy decision evidence, useful provider validation/message and normal dated enrollment selection. An authenticated caller cannot bypass it by changing free-form context or selecting another payer. Define replay semantics: exact prior result may replay only after current caller scope checks; it must not silently re-evaluate under a different policy.

Acceptance: D, D-10 accepted, D-11 refused; Istanbul/UTC midnight divergence; scoped and unconfigured programs; historical effective-version selection; no unauthorized payer/person access; exact replay versus changed-input conflict; refusal produces no wallet/account/balance mutation and stores only the audited rejection evaluation. Run focused domain, native PostgreSQL and authenticated handler tests plus provider UI tests.

## P2 — specialty treatment-report details

Covers MED-REPORT-004/005/007, with regression of REPORT-001/003/008/009. Add bounded structured report details for attempt count, factor, female/male diagnoses, shared child, stem-cell treatment and diagnosis explanation; external report number and preparation type are separate from the generated Kapsora reference. Support explicit unknown/unset versus false. Use generic subtype configuration and existing coded diagnosis/service catalogs; subtype constraints are versioned configuration, not bank switches. Speech therapy selects configured service definitions; the PDF text says five options but does not enumerate them, so do not invent those five codes. IVF fields are described as UI-optional but expected in the report; retain attachment/narrative support and do not assert every field is legally mandatory for every subtype.

Persist/copy these details through correction versions, expose them only to clinical roles and scope them like existing summaries. Reviewer and provider pages must create, edit, read and correct them. External report-number uniqueness is not established by the PDF: choose/document a bounded product rule rather than claim global uniqueness. Preparation-type vocabulary must be configured or explicitly recorded as a product vocabulary.

Acceptance: create/read/update/correct round trip; approved/rejected immutable original; irrelevant subtype detail refusal or explicit clearing rule; valid integer count and bounded text; unknown boolean preserved; configured speech service accepted and foreign/disabled service denied; financial role redaction; report document/approval gates still hold; stale edit refused. Include native persistence and UI tests, not domain validation alone.

## P3 — canonical printable provision artifact

Covers MED-APP-003/004 and MED-INPAT-007; incorporate APP-002 reference mapping. Define one Kapsora provision artifact with linked application/request, authorization and tracking/case references. Those links are the product mapping; no invented B/P/T-compatible bank identifiers. Generate a server-owned immutable snapshot and printable artifact with a template version, content hash, generation actor/time and revision/source linkage. The artifact must be available from detail and search/history for reprint. Reprinting the same revision reproduces the same content and records access; it does not create a second authorization.

Record recipient signature collection as an explicit attestation/evidence record tied to the exact artifact revision, including collector/time and optional clean signed-document linkage. An uploaded screenshot cannot substitute for the server-generated original. Do not promise image-content detection or cryptographic/e-signature validity. A scanned signed copy and the canonical original are distinct evidence roles. Use existing scan/scope/retention controls, not a new unrestricted document store.

For configured inpatient provision templates, require completed discharge data before generation per PDF p. 12 and preserve the relevant stay snapshot. Do not block unrelated outpatient forms. Updated clinical facts require a new artifact revision and fresh signature linkage; historical bytes remain auditable.

Acceptance: outpatient generate/download/reprint; same immutable revision/hash; inpatient missing discharge refused then discharged generation succeeds; foreign provider/person refusal; signature evidence points to exact revision and clean owned document; arbitrary upload cannot become canonical original; stale request and duplicate generation handled atomically; print layout inspected with long Turkish names, multi-page content and empty optional values. Artifact must be genuinely downloadable/printable, not only a JSON DTO.

## P4 — non-SUT devices and surgery/HUV details

Covers MED-SVC-002/005/006; regress SVC-001/003/007 and claim-to-invoice pricing. Inspect `internal/catalog`, `internal/claim`, existing pricing and provider claim editors before adding fields. Add an explicit code-system/item-kind path for a device barcode when no SUT code exists, preserving raw code as text (including leading zeros), description, price source and effective version. Use existing catalog/contract maintenance and authority; do not turn manual barcode input into unrestricted arbitrary reimbursement. Barcode format/namespace is configurable; the PDF establishes neither global uniqueness nor a GTIN-only check digit rule.

Add surgery metadata for operator, anesthetist, operating-room-use item and optional special-circumstance criteria, with scoped practitioner/service references. Implement a generic versioned conditional pricing rule only through existing trusted price/configuration authority, preserving the selected rule, inputs, base and resulting amounts in an explanation snapshot. Unknown/unconfigured HUV criteria cannot silently change reimbursement. The guide establishes that optional criteria affect calculations, but supplies no criteria list, multipliers, stacking order or formula. A synthetic configured example proves engine behavior; it does not establish HUV tariff parity.

Acceptance: barcode round trip with leading zero; SUT and non-SUT branches; price source and date selection; disabled/foreign catalog reference denied; normal surgery with no special criteria; configured condition applies once with deterministic decimal rounding; unknown criteria refused/manual-reviewed without guessed amount; correction preserves earlier pricing; negative/race and invoice amount consistency tests. Provider editor must make both paths usable.

## P5 — following-month exception configuration

Covers MED-BATCH-002; regress BATCH-001/003/004. Reuse `monthly-invoice-count-v1` and coupled snapshot/proof engine. Finish a usable, source-linked project profile and admin explanation/preview for the baseline's less-than-50 preceding-month condition. Explicitly record date basis, status denominator, tenant/provider/payer grouping, unbatched membership, mixed-month behavior, repeated batches and whether both min/max are waived. Each choice not resolved by PDF p. 19 is a product configuration decision, visible in the profile and evidence, not an asserted bank fact.

Prefer safe existing capabilities over adding a second count engine. Do not claim a historical month-close guarantee from a command-time repeatable-read snapshot. Activation requires the existing maker/checker policy procedure; synthetic fixtures may exercise configured variants without activating a real operational payer. Unknown legacy lineage must remain unknown and be handled explicitly.

Acceptance: actual source population 49 versus 50; 50/100 regular accepted and 49/101 regular refused; configured exception minimum/maximum effect; calendar month/year boundary and tenant time zone; mixed/foreign/previously batched selection; concurrent submission and correction lineage; preview/command agreement; replay/scope; inactive profile preserves existing behavior. Existing passing tests count as evidence when rerun in the recorded environment; do not rewrite them merely for naming.

## P6 — close the entire catalogue, not only six gaps

Produce a new row-by-row crosswalk for every stable catalogue ID with current file/command/UI evidence, acceptance receipt, scope, and final disposition. Preserve the original October historical statuses. Allowed final dispositions: implemented and tested; mapped to an explicitly documented generic equivalent; legacy portal-only; externally supplied configuration still required (with the exact missing values named). Do not collapse all partial rows into done.

Review the remaining families explicitly: admission report-date match and terminal/new-process handling; extension versus close/reopen mapping; required report/support documents; approval-before-invoice; dated stay segments and duplicate quantities; service-card correction abandonment and repeat behavior; external invoice number later update and invoice summary print; search date/creator/stage and cross-links; practitioner required attributes and protected identities. Reuse the A01–A18 evidence where its exact assertion fits. If a material behavior remains absent, assign a bounded Sol implementation package with exclusive files and acceptance; a documentation mapping alone cannot stand in for a missing workflow.

The manual's rejected/cancelled semantics are record-specific. Do not reopen terminal invoices because a report/card can be re-entered. Portal login/runtime requirements and TCKN usernames are not instructions to weaken Kapsora identity handling. Bank review/signature display names must be mapped explicitly; a Kapsora APPROVED label cannot imply an external bank approval.

## Integration and completion gate

For each package record changed files, migration/schema effects, source pages, explicit product assumptions, exact commands/results and known limits in `docs/delegation/medigap-<package>-20261111.md`. Preserve failed receipts and corrected reruns. Root serializes generation and runs the affected backend/native suites, migrations and API contract checks, then frontend typecheck/build and targeted UI tests. Run a synthetic end-to-end provider → reviewer → invoice journey covering new report details, provision output and non-SUT/surgery paths; include an unauthorized scope refusal and one stale/duplicate action. Use the local environment first; hosted proof is separate and only claimed if actually deployed/tested.

First concrete receipts: P1 stores native D-10/D-11 and time-zone-boundary results with scoped API response codes; P2 stores a synthetic create/read/correct response proving structured fields persist and a financial-role response proving redaction; P3 stores the printable output, its immutable digest/reprint equality result, signature revision linkage and missing-discharge refusal. Put executable logs and artifact samples beneath `tmp/medigap-completion-20261111/<package>/` and link them from the durable package report. Do not put clinical values or real identifiers in generic audit/log samples.

Completion means usable persisted API and UI behavior, authoritative server enforcement, passing meaningful checks and a complete current crosswalk. It does not mean live bank connector operation, accounting integration, backups, external acceptance, invented HUV tariff data or an invented five-item speech catalogue. Unspecified external values must remain visible configuration requirements while their generic consumers are completed and tested.

## Final execution status — 2026-11-11

The scoped P1–P6 implementation work, including Q/R stay billing and required-report gates and F search/print closure, is complete; no further code work is pending under this plan. Final local claim/health suites, lint, all-eight typechecks, contract validation, frontend run (186 files/1,348 tests), configured browser checks, package build, root compile and package upload/readback/rollback passed. The full schema suite had one enum parsing failure; its YAML AST fix passed a focused retry, but the full suite was not rerun. Package `20261111-medigap-completion-rc1` is uploaded and rollback-verified; manual restart/activation remains pending, so the latest verified active hosted release is still `20261111-help-panel-rc2`. The complete browser upload-to-sign journey remains a separate verification caveat. See the [final integration receipt](../delegation/medigap-integration-20261111.md) and [52-row crosswalk](../delegation/medigap-completion-crosswalk-20261111.md).

### Hosted staging update — 2026-11-11 12:23 UTC

Package `20261111-medigap-completion-rc1` is now confirmed active in staging, with matching hashes for all three SPAs and healthy/ready status. This supersedes the earlier pending-restart checkpoint above; it does not close hosted acceptance. Root's five-role browser retry is in progress: admin and member have passed so far, and Sol's signature flow is at record collection. Keep the full upload-to-sign browser journey open until final results are recorded in the [integration receipt](../delegation/medigap-integration-20261111.md).

### Hosted retry findings — prior checkpoint (superseded by rc2 update below)

At that checkpoint, the subsequent hosted retry had passed all five roles individually. The billing retry passed after correcting the classifier/UI test: intended `404 ELECTRONIC_NUMBER_NOT_FOUND` is an empty state, not an unexpected error; classifier 7/7, hosted billing 1/1 in 28.9s, zero unexpected desktop/mobile errors. Provision browser generation, hash verification, upload, CLEAN/HEALTH classification and exact request linkage passed; signature collection returned 422 due client/server clock boundary. The optional-server-time fix then passed native provision/real API omitted-time, replay and invalid-time checks, provider/backoffice UI 2/2, and targeted ESLint/Prettier. rc2 contract had 0 errors/32 existing warnings and Go lint 0 issues; full typecheck rerun and rc2 build were underway. No rc2 upload was claimed. The hosted upload-to-sign retest remained open.

### rc2 local verification update — prior upload checkpoint

The full eight-package typecheck now passes (`medigap-rc2-typecheck-final`); rc2 contract validation has 0 errors/32 existing warnings, Go lint has 0 issues, and package/source compile plus static ELF verification passed. Linux smoke passed (health 0.226s, SIGTERM 0.007s). rc2 is built and verified but not uploaded; rc1 remains active. A fresh hosted browser spec for the corrected signature flow is waiting for rc2 activation, so the upload-to-sign journey and hosted final acceptance remain open. See the [integration receipt](../delegation/medigap-integration-20261111.md).

### rc2 upload status update

rc2 was uploaded at 12:39:29 UTC with successful readback and rollback-to-rc1 verification. The 12:40:28 UTC live check showed `restartRequired=true`, while rc1 remained active with health/readiness ready; user restart is pending. The fresh hosted signature browser spec remains queued for rc2 activation, so no final hosted acceptance is claimed.

### rc2 live activation and provision journey

At 14:06:42 UTC, rc2 was confirmed active with all three SPAs matching, health/readiness ready, and `restartRequired=false` (`medigap-completion-rc2-staging-live-check.json`). The fresh full browser provision upload-to-sign passed 1/1 in 20.2s (`medigap-rc2-provision-browser.log`; JSON evidence in `tmp/medigap-rc2-provision-browser/`). Root's final five-role suite remains in progress at 2/5 passed; overall hosted acceptance stays open until those results finish. See the [integration receipt](../delegation/medigap-integration-20261111.md).

### Final hosted scoped acceptance

The final hosted acceptance summary `tmp/full-acceptance-20261110/medigap-rc2-hosted-acceptance-summary.json` validates all three final jobs at exit 0, active rc2, five role journeys with 58 page checks and zero unexpected errors, and provision signature completion with persisted timestamp/document readback. The scoped hosted Kapsora gates are closed. This does not claim external bank acceptance, accounting, backups, or a full schema rerun after its focused enum parsing fix.
