# İş Bankası sağlık finans pilotu

**Current local binding (2026-10-13):** A durable DEMO_A local binding now exists; see the [binding closeout](isbank-local-binding.md) for immutable IDs, migration/backup, role, publication and preview evidence. The pilot program and plan remain DRAFT with no entitlements, so this does not establish bank acceptance or authorize patient-flow use. The earlier source and implementation checkpoints below remain historical evidence.

**Evidence checkpoint:** 2026-10-13. The user-selected Isbank pilot uses the user-accepted PDF as the current project/pilot baseline; new rules may be added. This project decision is not external bank confirmation, contract interpretation, activation, or institution acceptance. HF-01 remains ACTIVE; ADR-024 is Accepted as project architecture. Institution-specific binding and live acceptance remain open.

**HF-01.3m closeout:** Final local source-evidence, regular-count command, UI/browser visual, format/lint/build, API/vet, generator and disposable-service cleanup checks pass. The earlier broad db/tests attempt failed on a stale 67-vs-69 expectation and timed out at 900s; the later serial isolated retry passed in 907.628s: 205 top-level tests passed, 0 failures, 0 skipped, exit 0. Command: go test ./db/tests -count=1 -p=1 -parallel=1 -timeout=30m -json with KAPSORA_TEST_ADMIN_DATABASE_URL set to the disposable native PostgreSQL instance. TestWorkflowCompositeKeysStayInsideTheTenant passed. Logs: tmp/hf013m-db-retry.jsonl (PowerShell UTF-16 JSONL), tmp/hf013m-db-retry-exit.txt; status parser: tmp/hf013m-retry-status.py. the full policy PostgreSQL package and targeted migration pass. This pilot remains synthetic and does not bind an institution/facility, certify production IAM, or establish external policy acceptance. See the [3m report](../delegation/HF-01.3m-report.md).

**HF-01.3n current verification:** Authenticated source-linked policy/consumer tests passed (5.042s/15.056s), and the scoped six-package API aggregate passed 67 tests. Maintained lint (129 packages), scoped vet/gofmt and 61-file generated-hash comparison pass; billing application aggregate passed 116 tests in 523.503s (zero failures/skips); final cleanup is complete (`tmp/hf013n-cleanup.log`). Numeric values come from the accepted PDF project baseline, while tenant/provider/payer IDs, actors, dates and scopes are synthetic. This is not production IAM, live activation, institution acceptance or full MEDIGAP parity. See [HF-01.3n report](../delegation/HF-01.3n-report.md).

**HF-01.3o payer-scoped admission:** The bounded local capability applies payer > tenant > default resolution only to backdate and future inpatient admission windows. Focused policy and authenticated real-router checks pass. Corrected policy PostgreSQL/cmd-api retry passed 79; composed latest-per-package evidence totals 211 unique affected Go tests passing. Full `db/tests` passed 206 tests; final UI, maintained lint, scoped vet, generator no-drift and native cleanup pass. The initial monthly-count privilege failures remain documented and were fixed by narrowing migration grants without weakening tests. See the [3o report](../delegation/HF-01.3o-report.md). The PDF's stated numeric baseline remains project evidence only; test identities and dates are synthetic. This does not establish actual payer relationships, live activation, institutional acceptance, or outcome parity.


## Source record and confidence

The bounded `ISBANK_PDF_REGULAR_COUNT_LOCAL` source-evidence and regular-count scenario records local outcomes for 49/50/100/101 and immutable `MED-BATCH-001` references; see [HF-01.3m](../delegation/HF-01.3m-report.md). HF-01.3n now adds authenticated, source-linked `CreateStay` and `SubmitBatch` local command cases with the same numeric limits, date/timezone boundaries, provenance and current-authority replay checks. The scoped API aggregate passed 67 tests and the serial billing application aggregate passed 116 tests in 523.503s; final cleanup is verified (`tmp/hf013n-cleanup.log`). Neither pilot binds real institution/facility identifiers or certifies deployed IAM. See [HF-01.3n](../delegation/HF-01.3n-report.md).

The official [Türkiye İş Bankası Sağlık Provizyon Sistemi Sağlık Tesisi Kullanım Kılavuzu PDF](https://gorsel.isbank.com.tr/medigap/MEDIGAP_ST_KK.pdf) was fetched and checked on 2026-10-13. Its SHA-256 was `259a252fabc218367443e34acc0b92ad8063f4ead573d8615797af49348df1d0`; it was byte-equal to the supplied 47-page local copy. The cover is visually marked revision 1.9; the PDF metadata says created 2020-05-12 and the HTTP Last-Modified header says 2020-05-22. Neither is a policy effective date. Per the user's 2026-10-13 decision, the PDF is the accepted current project/pilot baseline; its age and lack of a stated effective date do not block that project decision. This does not establish current contractual rules externally.

The accepted source has now been covered across all 47 physical PDF pages in the [page ledger and atomic rule catalogue](isbank-rule-catalogue.md). The official-site [public-source audit](medigap-public-source-audit.md) records both requested Medigap homes, 32 byte-identical paired Facility/index-linked pages, and supplemental home links. Its 69 HTML response records include 68 HTTP 200 responses and one 404 for the VakifBank guide URL. The Isbank video index lists 18 clips; only the icmal-creation clip was visually sampled, and it shows a user-acceptance/test environment. The source audit does not establish current production behavior or full rule parity. Public pages do not establish which legal İş Bankası entity contracts with or pays a particular facility. The exact contracting entity, tenant ID, payer UUID, currency, time zone, program, effective date, and maker/checker identities are all unbound; no values are inferred here.

| Public evidence | What it supports | Confidence and limit |
|---|---|---|
| PDF p. 9 | Inpatient admission dates may be entered up to ten days back; future admission approval is not allowed. | Accepted project/pilot baseline: backdate 10/future 0. Implementation mapping and date semantics remain to be bound. |
| PDF p. 5 | A ten-day past-period rule is described for entitlement querying. | Do not reuse it as an admission rule. It concerns a different operation. |
| PDF p. 19 | Batch size is stated as minimum 50, maximum 100. If fewer than 50 invoices were formed in a month, invoices that could not be batched may be batched in the following month regardless of count. | Accepted regular baseline: minimum 50/maximum 100. Kapsora now has a generic, explicitly configured monthly count-exception capability, but the PDF's formed-pool scope, waiver semantics, mixed-month handling, and any İş Bankası configuration/activation remain unbound. |
| Admission API | Treatment group values include A (Ayakta), Y (Yatan), and G (day case). | Public API vocabulary; no verified equivalence to Kapsora's health case-type enum. |
| Invoice API | `InvoiceDateTime` is required; `HealthFacilityDocumentAddModels` is required. `RequestedTotalPrice` is optional and checked against the computed service total. | Does not establish image-required policy, or Kapsora allocation tolerance. |
| Facility/version page | Revision 1.8, dated 2023-10-13, is visible for a batch-number response change. | Does not update the PDF's policy date or establish today's business rules. |

## Crosswalk to Kapsora policy fields

The defaults below are Kapsora registry defaults, not values attributed to İş Bankası. The registry is defined in [`registry.go`](../../internal/healthfinancepolicy/domain/registry.go). “Unspecified” means the reviewed public material does not establish a bank value.

| Kapsora field | Existing local default | İş Bankası evidence and current status |
|---|---:|---|
| `health.inpatient.backdate_days` | 3 days | PDF p. 9 sets the accepted project/pilot baseline to 10 days for inpatient admission entry. Mapping to this field and date semantics remain to be bound. The p. 5 entitlement-query window is a separate operation. |
| `health.inpatient.future_days` | 30 days | PDF p. 9 sets the accepted project/pilot baseline to 0 future days. Mapping to this field and date semantics remain to be bound. |
| `billing.allocation_tolerance` | 0.01 | Invoice API's optional requested total is compared with computed service total. This is not evidence for Kapsora allocation tolerance. **Unspecified.** |
| `billing.invoice_requires_image` | `true` | API requires a document model, but reviewed material does not confirm an image-specific requirement. **Unspecified.** |
| `billing.batch_min_invoices` | 1 | Accepted regular project/pilot baseline: 50. A generic monthly exception can explicitly waive configured lower/upper bounds after its configured population decision. This is not an İş Bankası configuration or activation; the bank's formed-pool scope and waiver effect remain unspecified. |
| `billing.batch_max_invoices` | 500 | Accepted regular project/pilot baseline: 100. The generic capability can explicitly configure the upper-bound waiver, but whether the PDF's exception waives this bound remains unspecified and no bank-specific activation is recorded. |
| `billing.batch_decision_threshold` | 100000 (currency unbound) | No decision amount established by reviewed sources. **Unspecified.** |
| `billing.settlement_checker_threshold` | 50000 (currency unbound) | No settlement checker amount established. **Unspecified.** |
| `billing.reimbursement_duplicate_window_days` | 180 days | No reimbursement duplicate window established. **Unspecified.** |

The PDF's preceding-month exception is accepted as part of the project/pilot baseline. Kapsora now implements a generic typed monthly count condition, server-side tenant-scoped aggregation/proof, and separate one-way activation; see the [HF-01.3l report](../delegation/HF-01.3l-report.md). The condition explicitly configures date basis, tenant-local facility cohort, optional exact health-case grouping, invoice statuses, command-snapshot population timing, the previous calendar month relative to the batch-period start, all-members-in-source-month behavior, an exclusive threshold, and whether to waive the lower limit, upper limit, or both. The resolver uses one repeatable-read MVCC snapshot for coupled policy heads, aggregate inputs and child proof; its capture timestamp is observation metadata, not a wall-clock commit cutoff, and no historical month-close guarantee exists. Its presence does not establish that these options match İş Bankası's rule. The PDF's denominator may mean all invoices formed, eligible invoices, invoices in a provider/domain/treatment group, or another pool; “not batched,” mixed-month handling and repeated batches remain definition questions. Kapsora's selected batch count is not automatically the bank's monthly formed-invoice pool. No bank-specific value or activation is claimed, and no MEDIGAP-to-Kapsora treatment-group mapping is inferred.

## Grouping period and rollout boundary

The PDF's Ayakta/Yatan selection and the API's A/Y/G treatment groups do not automatically map to Kapsora's `HEALTH_CASE_TYPE` values OUTPATIENT, INPATIENT, CHRONIC, MATERNITY and OTHER. The API's day-case value G has no verified mapping. **Mapping unconfirmed:** do not infer that CHRONIC or MATERNITY defaults to another group, or activate case-type grouping from these labels alone.

No reviewed source defines an İş Bankası invoice-period start, month-boundary carry-over rule for Kapsora, payer-domain grouping, calendar zone, currency scope, or effective date. The PDF's special prior-month count exception does not supply those missing values. The API treatment-group vocabulary also has no verified mapping to Kapsora case types; that mapping remains open. Bank-specific admission support also needs payer scope/context work if a tenant is shared across payers, because the current admission fields are tenant-scoped.

Before activation, bind the applicable scope IDs and effective date, inventory the facility's actual current legacy values and zone, and publish a complete legacy-equivalent schedule with an author and independent checker. Prove parity for eligible existing field tuples before activating those fields; record the admission calendar-transition acknowledgement separately; and acknowledge batch eligibility as a new gate, distinct from legacy parity. Numeric admission parity alone does not prove equivalent calendar outcomes. Then publish the accepted PDF values as a separate, versioned, effective-dated publication, after their implementation mappings and date semantics are bound. The accepted PDF baseline values are inpatient backdate 10/future 0 and regular invoice batch minimum 50/maximum 100; they are project decisions, not evidence that those mappings or date semantics are already bound. Keep unresolved fields at their proven legacy behavior. Do not activate inferred group mappings. The following-month count exception's monthly pool and waiver scope remain unspecified, and its operation must not be claimed. A later acceptance case must exercise clarified count behavior, grouping, and date boundaries against the actual command in an isolated pilot environment before live activation.

The user selected İş Bankası as the pilot and accepted the PDF as the current project/pilot baseline. Future modifications should be versioned and assigned an effective date; adding a new rule type may also require implementation work. Scope IDs, effective date, field mappings, and unresolved exception semantics remain unbound. No live tenant activation, operator database change, grant, deployment, or institutional acceptance is recorded.

## Continuation after the completeness review

The [evolving-rule plan](../delegation/HF-01-evolving-rules-plan.md) records the revised delivery
sequence. The [source catalogue](isbank-rule-catalogue.md) accounts for all 47 PDF pages and
maps individual requirements to consumers and implementation status; the [HF-01.3l report](../delegation/HF-01.3l-report.md)
summarizes the new generic monthly exception capability and its limits. The [public-source audit](medigap-public-source-audit.md)
records both requested Medigap home pages, 32 paired static service/document pages, supplemental links,
and the separate VakifBank outer portal. Complete source coverage is not complete implementation
coverage or bank parity. Admission extensions, treatment
reports and attachments, service-card replacement, electronic invoices, and administrative
workflows require explicit consumer mapping. Portal setup instructions remain source context,
not instructions to operate or install anything on the user's computer.

## Source facts and tentative interpretations

The [HF-01.3m report](../delegation/HF-01.3m-report.md) records immutable source references on policy content and eligibility schedules, plus a synthetic regular-count command scenario. Its PDF reference is limited to the numeric 50-100 mapping; metadata does not prove verification or approval, and broader rule coverage remains open.

On 2026-10-13 the user warned that their clarification answers might be mistaken or incomplete.
Keep those answers as hypotheses until checked against source evidence and executable examples;
do not convert them automatically into a bank-specific publication or activation.

| Item | Evidence and decision status |
|---|---|
| Regular 50-100 invoices; following-month exception when fewer than 50 were formed | Accepted PDF p. 19 text. This is a rule baseline, not proof that the conditional behavior is implemented. |
| Selected facility and outpatient/inpatient batch choice | Explicit PDF p. 19 context; facility-specific session credentials in the public session contract corroborate the facility context. This does not specify every dimension of the monthly count denominator. |
| Invoice date as the monthly basis | The API requires an invoice date and the PDF describes invoice entry/creation. The user's invoice-date answer is a plausible interpretation, not a demonstrated definition of the formation event. |
| Independent facilities counted together | Tentative user answer; not established by the PDF's selected-facility context or the public method contracts. A generic tenant-local all-provider capability is distinct from a verified bank-wide rule. |
| Both numeric limits waived | A direct reading of the PDF's "regardless of count" phrase, recorded as an interpretation. The public documents do not separately define the maximum waiver. Preserve independent nonempty/technical capacity and eligibility guards. |
| Internal case types versus MEDIGAP A/Y/G | Public vocabulary is verified; a complete Kapsora mapping is not. Unknown or mixed classification must not silently reduce a count. |

The [3l design](../delegation/HF-01.3l-implementation-design.md) therefore implements explicit
typed choices and protected decision evidence without selecting unverified bank values.
Source text, interpretation, confidence, publication and runtime evidence remain distinguishable.
