# I10-04 clinical projection authority plan

Date: 2026-10-15. Planning owner: Astra. Integration owner: root.
Status: COMPLETE for the bounded local implementation and verification. See the [final report](I10-04-clinical-authority-report.md). Shared reload/cleanup completed with the report-read slice; broader security work remains open.

## Purpose and release gate

This is the accepted next health-security task after the export authority source freezes.
It closes resource-scoped disclosure through the shared clinical projection and stored
clinical command responses. It has two dependent implementation steps under one closure
gate: resource-scoped projection, then protection of stored clinical responses. Fresh-response
changes alone cannot close this disclosure boundary.

No source finding below is represented as an authenticated reproduction or successful test.
The independent review must establish red behavior before implementation. Do not reopen the
completed settlement or reimbursement slices. Export work retains its own completion gate.

## Source-backed finding and contract

`internal/health/application/projection.go:96` grants clinical and sensitive projections
through `rc.Has`; it receives neither provider nor person. An unrelated provider's clinical
grant can therefore disclose clinical fields on a record reached through another grant.

| Consumer | Trusted resource identity |
| --- | --- |
| Case, encounter, diagnosis | Parent `CaseRecord.PersonID` and nullable `ProviderOrganizationID` |
| Medical report | `ReportRecord.PersonID` and nullable `IssuingProviderOrganizationID` |
| Inpatient stay | `StayRecord.PersonID` and `ProviderOrganizationID` |
| Claim and version | `ClaimRecord.PersonID` and `ProviderOrganizationID` |
| Invoice allocation descriptions | Invoice provider; individual allocation claim person if supporting PERSON authority |

Call sites are `internal/health/application/{case,encounter,diagnosis,report,inpatientstay}.go`,
`internal/claim/application/service.go:210`, and
`internal/billing/application/service.go:204`. Billing currently makes one context-free
projection decision for an entire invoice.

The governing contract is [WP-I5-01 sections 2.2-2.4](WP-I5-01-health-case-encounter-visibility.md),
[WP-I5-04 section 2.5](WP-I5-04-health-claim.md), existing projection tests, and
`identity.RequestContext.PermissionScopes`: scopes belong to the permission's app-eligible
grant. The default MEMBER role has no clinical permission; this work must not grant one.

## Projection authority

- Extend the shared clinical decision with trusted resource context.
- Evaluate `health.clinical.read` and `health.sensitive.read` independently against the
  same resource.
- Accept valid TENANT authority; valid ORGANIZATION authority only for the record's
  matching, non-null provider; PERSON authority only for the exact stored person and a
  valid resolved person binding. Do not use `SelfPersonID` as authority.
- Missing, malformed, zero, unrelated or unsupported provenance fails closed. An unrelated
  flat scope or unrelated permission cannot widen clinical access.
- Preserve financial-only requests, the existing sensitive-purpose ladder, list narrowing,
  denial semantics and access-audit behavior.
- Use each row's context on mixed lists. Never compute projection once for a whole page.
- Preserve the existing billing rule that invoice descriptions use STANDARD projection;
  introducing case-sensitive billing classification and purpose headers is a separate
  contract change.
- For billing, a provider-scoped clinical grant applies to that invoice provider. A PERSON
  grant must never expose every person's descriptions on a mixed-person invoice. Either
  add trusted allocation-person data and require authority for every disclosed allocation,
  or conservatively keep the invoice financial when its clinical contents cannot all be
  authorized. Do not infer a person from the caller or request.

Fresh commands already using these view builders must receive the corrected projection.
`CreateEncounter`, `EndEncounter` and `PutDiagnoses` currently require clinical permission
by presence in transport; enforce their existing clinical prerequisite against the actual
parent resource. `PutDiagnoses` returns an authoring receipt rather than a projected read:
preserve its established authoring semantics, but do not let a B-scoped clinical grant
authorize A's diagnosis write or receipt.

## Stored clinical response protection

Most health and claim mutations use generic idempotency and bypass projection on replay.
Invoice guards check command/provider authority but do not protect cached CLINICAL bodies.
A caller can therefore retain a clinical receipt after its clinical grant is removed.

Add an opt-in response-aware replay authorization seam, leaving unrelated routes unchanged.
The existing `BeforeStoredResult` callback receives no response body, so it cannot distinguish
a lawful financial receipt from a cached clinical one.

Required behavior:

- Refresh current authorization after the lock wait.
- Preserve exact response bytes when the stored response remains authorized.
- Deny a cached clinical response whose resource-scoped clinical authority has disappeared.
  Do not rewrite or reexecute its business command.
- Financial receipts remain replayable under their existing command authority; do not
  require clinical permission unconditionally.
- Preserve restored-grant exact replay and duplicate-effect invariants.
- Derive receipt identity from the original response/resource, not mutable current body
  values or the actor's newly bound person.
- For sensitive projected receipts, preserve enough original server-derived classification
  to prevent a later case reclassification from making old sensitive content replayable
  with weaker authority. Inpatient commands accept access-purpose headers and can produce
  these receipts.
- Keep original sensitivity/context metadata internal to the receipt envelope; no public
  API field or clinical text in logs. An optional envelope extension needs no schema
  migration. Legacy clinical receipts lacking sufficient context must fail closed where
  safe authorization cannot be established.

Do not make a speculative global idempotency rewrite. This optional seam exists because
clinical and financial receipts from the same operation require different current authority.

## Replay-gate scope clarification (2026-10-15)

The optional clinical-response seam does not require a new command-specific base resource
scope gate for every health and claim mutation. The minimum contract is:

1. Re-resolve the current session/app/tenant authority after the idempotency lock wait and
   recheck the route's existing command permission expression. Preserve existing alternatives
   and existing command-specific resource gates. Do not require a separate read permission
   to replay a command receipt.
2. For a stored CLINICAL projection, additionally require current clinical authority for
   the original response's resource identity. Apply the stored sensitive-projection
   requirement where relevant, with the original classification/context protections above.
3. A stored FINANCIAL projection needs the existing command permission expression and any
   existing command-specific resource gate, without an added clinical permission. The
   exception is a command whose own existing prerequisite includes clinical authority:
   create encounter, end encounter and put diagnoses must still satisfy that prerequisite,
   scoped to their original parent resource, even if the receipt is financial or empty.
4. Never rerun state transitions, ETag comparisons, maker/checker decisions, review-stage
   business rules or financial effects merely to authorize replay. Revocation of the
   required current permission is a denial; restoration permits the same authorized bytes.

The permission expressions come from the actual handlers:

| Commands | Current command permission expression |
| --- | --- |
| Case and inpatient commands | `health.case.manage` |
| Create/end encounter and put diagnoses | `health.case.manage` AND resource-scoped `health.clinical.read` |
| Medical report create/patch/services/submit/cancel | `health.medical_report.manage` |
| Medical report start review/approve/reject | `health.medical_report.review` |
| Claim create/patch/lines, including case-source create | `claim.create` |
| Claim submit | `claim.submit` |
| Claim line decisions/approve/reject/return | `claim.medical.review` OR `claim.financial.review` |
| Claim cancel | `claim.cancel` |
| Invoice commands | `invoice.manage`, plus their existing provider-specific stored-result gate |

Medical report review uses its single report-review permission. The alternative review
expression belongs to claim review (`claimhttp.requireReview`); do not conflate them.

This slice adds resource scope to the clinical prerequisite and protects clinical response
bytes. It does not establish that a currently held base manage/review permission is scoped
to the original resource on every health or claim command. A financial receipt can therefore
still inherit a pre-existing base resource-scope defect where no scoped base gate exists.
Record that boundary explicitly rather than claiming general command authority repaired.
Do not weaken existing invoice or inpatient-create resource gates.

### Diagnosis authoring receipt

`PutDiagnoses` is an authoring receipt of the set the same actor submitted, not a general
sensitive-record read. The established command allows an appropriately scoped clinical
author to write sensitive diagnoses without `health.sensitive.read`. Preserve that rule.
Initial execution and replay require current `health.case.manage` and current
resource-scoped `health.clinical.read` for the original parent case. Do not add
`health.sensitive.read` or an access-purpose requirement solely because the authored set
contains sensitive codes. The ordinary sensitive diagnosis read endpoint retains its
clinical-plus-sensitive-plus-purpose rule.

Represent this distinction explicitly in the receipt authorization mode so that a sensitive
authoring echo cannot be mistaken for a general sensitive projection, or used to exempt
other clinical receipts. Keep the existing same-actor idempotency binding, original
resource identity, exact stored set and duplicate-effect guarantees. Losing the clinical
scope denies this receipt; losing only the sensitive-read grant does not invalidate an
otherwise authorized diagnosis authoring receipt.

### Sensitive projected receipt: replay purpose

A stored sensitive CLINICAL projection requires a current valid access-purpose header on
replay, in addition to current resource-scoped clinical and sensitive authority. Retained
original purpose metadata establishes what the original command did; it does not supply a
missing purpose on the new request. This follows the existing shared projection rule in
`health/application/projection.go`: sensitive clinical visibility requires the request's
purpose, and inpatient command handlers already parse that request through `accessRequest`.

Use the same purpose parsing and reference validation as the existing inpatient path.
Missing purpose receives the existing `ACCESS_PURPOSE_REQUIRED` refusal; an invalid purpose
uses the existing validation refusal. An explicit financial-only replay request must not
receive cached clinical bytes. Refuse that clinical replay rather than rewriting the stored
receipt or rerunning the command. A stored financial receipt does not acquire a purpose
requirement merely because its underlying case is now sensitive.

Do not change the idempotency request hash or add these headers to its identity in this
slice. The current valid purpose need not equal the original purpose: it is an authorization
condition for this disclosure, not a different business command or a reason to replace the
original command's metadata. Successful replay remains byte-identical and retains existing
no-duplicate business/audit-effect semantics. Preserve the original context separately for
classification and provenance; do not overwrite it with the replay header.

This rule applies to a sensitive projected receipt, including an inpatient command that
originally returned CLINICAL with a purpose. It does not apply to the `PutDiagnoses`
authoring-echo mode above: that command continues to require scoped clinical authority
without newly requiring sensitive-read authority or an access purpose.

## Exact response-bearing mutation coverage

| Family | Required commands |
| --- | --- |
| Health case/encounter | Create case, close case, create encounter, end encounter, put diagnoses |
| Medical reports | Create, patch, replace services, submit, start review, approve, reject, cancel |
| Inpatient stays | Create, extend, replace segments, discharge, cancel |
| Claims | Create, patch, replace lines, submit, decide lines, approve, reject, return, cancel |
| Invoices | Create (including correction with copied allocations), patch, replace allocations, submit, cancel |

Verify that case-source claim creation remains explicitly financial; it shares the create
wrapper. Exclude batches, settlements, reimbursements, claim adjustments and readiness
summaries from this clinical receipt change unless the response inventory demonstrates an
actual protected field. Their general authority defects are separate work.

## Independent red/green acceptance

Start the authenticated reproduction with broad base access to provider A and clinical
authority only for B. Assert that A's clinical sentinel is disclosed before the correction,
then require its absence afterward.

Use two providers, two people, standard and sensitive cases, a second tenant, and real
app-specific grants. Seed distinct sentinel strings in encounter notes/branch, diagnosis,
report type/summary/service notes/attachments, stay diagnosis/extension reason, claim
description/report reference/medical decision reason, and invoice allocation description.

Required cases:

1. Clinical A versus B; clinical A plus sensitive B; valid tenant clinical plus provider
   sensitive; malformed and missing provenance.
2. Mixed-row list, detail, diagnosis endpoint, claim current and historical versions, and
   invoice detail/command responses.
3. PERSON matches, foreign person, invalid or ambiguous binding, nullable provider, and
   mixed-person invoice safety.
4. Existing sponsor-HR financial projection, sensitive 428 purpose refusal, authorized
   sensitive reads and correct audit identities.
5. Clinical receipt followed by revoking/moving the clinical grant is denied; financial
   receipt remains replayable; restoring the exact grant permits byte-identical replay
   without duplicate effects.
6. Sensitive inpatient receipt, subsequent case reclassification and sensitive-grant loss.
7. A genuine idempotency lock wait with clinical authority changed while waiting.
8. Existing diagnosis authoring workflow remains valid; a mixed-provider clinical
   prerequisite fails before mutation.

## Ownership, dependencies and verification

1. After export source freezes, independent Sol owns a new authenticated clinical authority
   regression and the complete response/route inventory.
2. Implementation Sol owns the shared decision, health/claim/billing callers and clinical
   command prerequisites.
3. Root freezes that interface before assigning the replay seam and its exact route wiring
   to Sol. Avoid simultaneous edits to `cmd/api/main.go` or shared middleware.
4. Root owns integration, fixture provenance, disposable database lifecycle, scoped checks
   and final review. Luna may document measured results afterward.

Affected verification includes health/application and HTTP, claim/application and HTTP,
billing/application and HTTP, identity fixtures, `cmd/api`, and idempotency tests if its
optional seam changes. Run scoped vet, pinned lint and build. Regenerate sqlc only if
allocation identity queries change. Keep test counts and measured outcomes in the later
report; no success is claimed by this plan.

## Explicit remaining boundaries

General base-permission scope unions in health/claim, financial/identity record exposure,
report-type filtering inference, health access-log authority, and non-export document
clinical-link authority remain outside this closure. These remain security tasks. This
slice claims only the shared structured clinical-field and stored-response boundary above.

No browser/manual screen checks, external system tests, deployment, bank policy activation,
durable data changes or new role grants are included. Full clinical privacy certification,
full security completion and pilot admission remain unclaimed.
