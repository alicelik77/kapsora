# HF-01: Evolving institution rules

**Planning checkpoint:** 2026-10-13. **Status:** Proposed follow-up; this document records a plan, not implemented capability, live activation, deployment, or institutional acceptance. Planning and decomposition: Astra. HF-01 remains ACTIVE; ADR-024 is Accepted as project architecture.

Related: [pilot baseline](../pilots/isbank-health-finance-pilot.md), [ADR-024](../adr/ADR-024.md), [remaining local plan](HF-01-remaining-local-plan.md), [implemented batch eligibility evidence](HF-01.3k-report.md).

**Implementation follow-up:** [HF-01.3l](HF-01.3l-report.md) records the typed monthly-count capability, full PDF page catalogue, expanded public-source audit and current verification. Descriptions of the existing count gate and missing monthly capability below preserve this planning checkpoint; consult the follow-up for current implementation status. This bounded capability does not complete every MEDIGAP workflow or establish bank-specific rule bindings.

**HF-01.3m closeout:** The bounded immutable-source and synthetic regular-count slice is implemented and locally verified. Final browser/UI/backend checks and test-service cleanup are complete; The earlier 900-second db/tests attempt had a stale expected value (67 vs 69) and timed out; the serial isolated retry passed in 907.628s (205 top-level tests, zero failures/skips, exit 0). Remaining monthly semantics, other source-to-consumer mappings, bank binding, institution/ADR acceptance and live activation stay open. See [3m report](HF-01.3m-report.md).

**HF-01.3n follow-up:** Authenticated source-linked policy and consumer tests passed (policy 5.042s; three consumer cases 15.056s); the scoped six-package API aggregate passed 67 tests. Maintained lint (129 packages), scoped vet/gofmt, and the 61-file generated-hash comparison pass. The serial billing application aggregate passed 116 tests in 523.503s (zero failures/skips); final cleanup is complete (`tmp/hf013n-cleanup.log`). Numeric requirements follow the accepted PDF project baseline; test IDs, dates and scopes are synthetic. No live activation, production IAM certification or institution acceptance is claimed. See [3n report](HF-01.3n-report.md).


## Accepted baseline and coverage boundary

**Further implementation follow-up:** [HF-01.3m](HF-01.3m-report.md) adds immutable source annotations to scalar policy content and eligibility schedules, advisory coverage projections, legacy receipt compatibility, and a synthetic regular-count command scenario. Focused source, HTTP, migration/RLS, UI, and pilot evidence is recorded there. Bounded final repository verification and cleanup are complete; The earlier broad db/tests attempt failed on a stale 67-vs-69 expectation and timed out at 900s; the later serial isolated retry passed in 907.628s: 205 top-level tests passed, 0 failures, 0 skipped, exit 0. Command: go test ./db/tests -count=1 -p=1 -parallel=1 -timeout=30m -json with KAPSORA_TEST_ADMIN_DATABASE_URL set to the disposable native PostgreSQL instance. TestWorkflowCompositeKeysStayInsideTheTenant passed. Logs: tmp/hf013m-db-retry.jsonl (PowerShell UTF-16 JSONL), tmp/hf013m-db-retry-exit.txt; status parser: tmp/hf013m-retry-status.py. No production-IAM, institution, or ADR acceptance is implied. Other source gaps and unresolved monthly/A-Y-G/admission bindings remain open.

The user accepts the supplied 47-page PDF as the current project/pilot baseline. Its rules remain applicable unless changed, and new rules may be added. Reconfirmation of the PDF's currentness is not a prerequisite for this work. Preserve its source identity, hash, revision and page references. This project decision does not bind a live tenant, contracting entity, payer identity or operational effective date.

The accepted numeric requirements include inpatient backdate 10/future 0 and regular batch size 50–100. The following-month count exception is also part of the baseline, but its executable semantics remain open. The existing dossier's focused page checks are not a complete inventory of all 47 pages, and the nine-field policy registry is not complete MEDIGAP coverage.

Produce a page/section coverage ledger and an atomic requirement matrix before claiming full coverage. Classify every section as business rule, portal instructions, integration/protocol requirement, support/operational guidance, or explicitly out of scope. For every applicable rule record: stable rule ID, source page/section, concise meaning, owning command/domain, inputs, scope, date basis, result, exceptions, implementation status and acceptance case. Trace each rule to its consumer and test; record justified exclusions. Do not turn portal navigation or helpdesk instructions into configurable policies.

## Existing capability versus proposed work

| Area | Existing bounded implementation | Proposed extension or unresolved mapping |
|---|---|---|
| Values and versions | Nine typed fields; immutable content and effective-dated schedule revisions; range and dependent min/max validation. | Additional definitions and conditions require explicit contracts and consumers. |
| Scope and precedence | Admitted payer > tenant > documented default; overlap rejection. Admission fields are tenant-only; settlement and reimbursement are also tenant-only. | Payer-specific admission requires validated payer context before the gate. Program/contract/service scope in ADR-024 is not generally implemented. |
| Period and grouping | Separately activated period eligibility, bounded carry-over and optional internal health-case-type grouping. | Monthly formed-invoice count waiver and MEDIGAP A/Y/G mapping are not implemented by those features. |
| Administration | Typed draft/publication, preview, independent maker/checker, expected-head concurrency and separate activation controls. | New definitions, condition editors, impact simulation and capability/version validation must extend these paths. |
| Runtime evidence | Captured field provenance, effective dates, versions and audit for existing consumers. | New aggregate input evidence and compatible multi-family revision selection are required. |
| Recovery | Immutable old revisions; existing activation paths include one-way activation. | Corrective publications can restore earlier values prospectively. A legacy-mode rollback or deactivation feature must not be promised. |

Value changes, condition changes and new behavior are distinct. A supported field's value can change through publication. A supported condition type can be instantiated with validated parameters. A new input, calculation, scope, outcome or state transition may require implementation, migration and tests before administration exposes it. Existing pricing/CEL facilities are not automatically a suitable engine for this work; assess reuse separately without altering their semantics.

## Proposed rule contract

Separate three concepts:

1. **Definition/capability:** stable key and definition version; value or condition schema; supported scopes and operations; required facts; business-date basis; permitted effects; evaluator version compatibility.
2. **Published policy:** immutable content, source reference and change reason, explicit scope, effective interval, publication identity and maker/checker evidence.
3. **Evaluation:** command identity, captured revisions, validated context, actual facts/evidence, matched rule/exception, resolved values and outcome.

Use a bounded reusable typed condition model for the first new monthly-count exception. Specify its population, source month, target period, comparison and allowed effect. Do not introduce arbitrary executable code, unbounded formulas, general workflow scripting or unrestricted condition nesting. Start with explicit supported forms; add others only with concrete requirements. Unknown definition/schema/evaluator versions must produce explicit validation/runtime errors, not ignored rules or a permissive fallback. Rollout must keep readers compatible before new definitions can be published.

Resolve supported scope first, then apply only explicit exceptions to the selected rule. Publication must reject overlapping or simultaneously applicable exceptions whose combined outcome is undefined. Do not use last-write-wins or implicit numeric priorities. Validate resulting min/max and cross-rule dependencies, including inherited values, over all affected effective intervals. An absent field can inherit; an invalid applicable rule cannot fall through to a default.

An exception can change only its declared business-policy effect. Count permission cannot bypass invoice-date eligibility, grouping, authorization, tenant isolation, financial invariants, duplicate-payment protection or domain transition guards. Distinguish a condition leading to allow/reject/review from permission to perform a new state transition. New transitions need separate domain and authority design.

## Monthly count exception: required boundary before implementation

Agree an executable decision table for these questions before implementing the exception:

- What does a month in which invoices were "formed" mean: invoice civil date, database creation timestamp, submission timestamp or another event? Which zone and month boundaries apply?
- What exact population is counted: tenant, facility/provider, payer, domain, treatment group, currency and applicable statuses? It is not automatically the selected batch membership.
- How are cancellations, returns, rejected invoices, replacements/reissues, duplicates, late entry and later corrections counted? What does "could not be batched" mean?
- Is the population evaluated at command time or frozen at a defined period close? What happens if it changes after the month ends?
- Does the waiver affect minimum only, maximum only, or both? Does it permit all remaining invoices, only specific source-month invoices, mixed-month batches or repeated batches? Is it limited to the immediately following month?
- How does this count exception interact with separately required invoice-date carry-over and treatment-group eligibility?

Record examples with expected results at 49/50 source-month invoices and selected batch sizes below/at/above regular bounds, including partial batching and late corrections. Do not invent answers from ordinary min/max defaults. Nonempty-batch and other domain constraints remain independent.

`SubmitBatch` currently runs the count gate before period/grouping eligibility. Adding a carry-over record cannot make an under-50 batch pass. The implementation must obtain required context/facts and resolve the declared exception before the final count decision, while preserving all independent eligibility and transition checks.

Aggregate facts must come from authoritative server data with tenant/provider/payer isolation. Specify a consistent snapshot or period-close proof and protection against relevant concurrent inserts, cancellations, replacements and assignments. A batch-row lock alone does not freeze the monthly population. Persist enough evidence to explain the count later without copying sensitive invoice details into broadly readable audit fields.

## Time, revisions and reproducibility

Keep effective business time, each operation's selection date, and publication/knowledge time distinct. Preserve the implemented date contract unless a separately tested change is agreed: admission date for its policy selection, batch period start for count/grouping, and command-local day for the relevant financial threshold. Civil dates must not shift through UTC conversion; timestamp-based dates require the validated tenant zone.

Proposed pending-operation policy: previews are advisory; each real command evaluates the policy applicable to its defined business date from the captured published revision. Completed decisions and exact idempotent replays retain their original evidence and result. Later stages can legitimately use a different revision where their own date contract requires it. Explicitly decide the handling of backdated publications and pre-existing drafts; impact preview must identify affected pending operations. Any requested reevaluation is a new audited action, not a rewrite of the previous decision.

For conditional decisions retain definition/schema/evaluator versions, content and schedule IDs, activation/publication identities, business date and zone, context, population definition, actual aggregate value, snapshot/cutoff evidence, matched exception and final bounds/result. Link detailed restricted evidence where needed. Preserve enough inputs to reproduce the decision even if source records later change. Missing facts and unsupported classifications are explicit outcomes; never silently treat them as an allowed exception.

Existing count, threshold and eligibility families can capture their heads in separate reads. Their presence in one transaction does not itself establish one shared policy snapshot. For the coupled count-waiver/date/grouping decision, define a coherent captured revision set and validate its compatibility. Use a bounded shared capture or compatible publication binding, chosen in implementation design; avoid requiring an unnecessary universal policy engine rewrite. Preserve distinct command-date threshold semantics. Test publication interleaving between family reads, activation races and incompatible mixed revisions; reject or consistently evaluate rather than silently combining incompatible releases.

## Delivery phases and closure criteria

| Phase | Concrete outputs | Verification and closure |
|---|---|---|
| 1. Source coverage | All-page section ledger; atomic rule-to-consumer/status/test matrix; explicit exclusions and open definitions. | Every PDF section accounted for; no claim of complete implementation from numeric field coverage alone. |
| 2. Executable specification | Scope/date/outcome contract; monthly exception decision table; MEDIGAP mapping decision; definition/version compatibility and pending-operation rules. | Required examples have unambiguous results; unresolved semantics block only their dependent implementation. |
| 3. Typed backend slice | Supported condition schema, population query/proof, evaluator, coherent coupled revision capture, real-command integration and immutable evidence. | Unit and native PostgreSQL tests for boundaries, isolation, missing data, concurrent population changes/publications, atomic rollback and exact replay. No bypass of existing guards. |
| 4. Administrative vertical slice | DB migrations/constraints/RLS; API/OpenAPI and generated server/client contracts; UI condition forms, effective dates, preview/impact, publish/activation flows; mocks and localized errors. | App-role DB constraints; author/checker and stale-head tests; unsupported versions rejected; generator drift checks, affected UI tests, typecheck/build and relevant lint pass. UI offers only consumer-supported capabilities. |
| 5. Pilot evidence | Named isolated pilot configuration; source-linked accepted values; scenario evidence for actual commands and coupled policies. | 49/50/100/101 boundaries, month/year edges, mixed months, cancellations/reissues, late records, treatment groups, multiple payers/tenants, replay and publication interleaving. Count-waiver and date-eligibility cases tested independently and together. |
| 6. Controlled activation and operation | Bound scope IDs, zone/effective date and operators; compatibility migration/parity evidence; approved new policy publication; monitoring and corrective-publication procedure. | Preserve current legacy-equivalent activation requirements; publish PDF changes separately. New gates have their own acceptance, not a false legacy-parity claim. No unsupported waiver activated. Live completion requires actual deployment/activation evidence. |

Testing should follow the affected slice and required repository checks; broaden only when changes or failures justify it. Keep backend behavior, API errors, generated contracts, UI previews and actual command outcomes aligned. Financial effects, outbox/notifications and audit retain atomicity. Report tested results separately from proposed cases.

## Remaining decisions and independent progress

The unresolved business definitions are monthly population/date/status semantics, waiver effect and temporal extent, mixed-month handling, A/Y/G mapping, the actual admission payer relationship, and how backdated publications affect pending operations. Live binding additionally requires actual institution/tenant/payer IDs, zone, currency where relevant, effective date and authorized operators; do not invent these values.

Full source classification, the capability matrix, existing-consumer tracing, schema alternatives and independent tests/design preparation can proceed while these definitions are gathered. Build no speculative monthly semantics into code. The bounded design is ready for implementation only when its input/outcome examples and scope boundary are settled; completion of this plan does not close HF-01 or approve ADR-024.

## Appendix: whole-document coverage starting map

A separate 47-page reading/extraction pass and selective inspection of sparse pages supplied this starting map. It establishes section coverage, not a completed atomic rule inventory, verified consumer crosswalk or implementation acceptance. Preserve overlapping page ranges where sections share a page.

| PDF pages | Section/classification starting point |
|---|---|
| 1–2 | Cover and contents; source metadata/navigation. |
| 3–4 | Access/setup and divider; portal technical instructions. Historical IE/.NET 4.5 guidance is not a product installation requirement or bank business policy. |
| 5–6 | Entitlement querying; distinguish its date window from admission. |
| 7–13 | Applications and inpatient workflow. |
| 13–17 | Service cards. |
| 17–18 | Invoice creation. |
| 18–19 | Batch creation and count exception. |
| 20–31 | Treatment reports and associated forms. |
| 32–34 | Common operations and application search. |
| 35–36 | Service-card correction/repeat. |
| 37–38 | Invoice/e-invoice operations. |
| 38–39 | Batch search. |
| 39–40 | Tracking. |
| 40–41 | Report search/worklist. |
| 42–43 | Physicians. |
| 44–45 | Facility users. |
| 46–47 | Screenshot/blank material and contacts; classify separately from business rules. |

Priority extraction candidates beyond the initial numeric fields include admission/report date matching and terminal rejection with a new process (p. 9); stay extension/discharge and physician/supporting-document workflow (p. 10); discharge/form details (p. 12); the distinction between screen images and authorization forms (p. 13); service-card approval before inpatient invoicing (p. 17); report/attachment requirements affecting service-card saving (p. 20); speech-therapy service count and fertility-specific fields (p. 21); report member/physician/attachment fields (pp. 23–26); service-card cancellation and replacement during correction (p. 35); conditional e-invoice numbering (p. 37); physician identity/registration/diploma/specialty requirements (p. 43); and facility-user identity requirements (p. 45).

These are inventory candidates requiring precise entity, trigger and consumer mapping. In particular, correction of a rejected/cancelled **service card** is not evidence that a finally rejected Kapsora **invoice** may reopen. Stay extension instructions must be mapped before changing the stay lifecycle. Sensitive identity fields belong to their owning validated data/authority contracts, not indiscriminate policy audit payloads. Report templates, workflow transitions, integration formats and field validation may need separate implementation work outside the nine-field health-finance policy registry.
