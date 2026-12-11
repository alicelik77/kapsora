# HF-01 remaining local implementation and acceptance

- Planning owner: Astra (`gpt-6-astra`), refreshed 2026-10-14.
- Current state: **L1-L9 local implementation COMPLETE**, accepted by Astra on 2026-10-14. HF-01 institutional/production acceptance remains separate; no full MEDIGAP parity is claimed.
- This document supersedes its 2026-10-12 queue. That queue's registry, period/carry-over,
  optional case-type grouping and bounded HF-01.4 evidence work has since been delivered.

## Final local completion judgment (2026-10-14)

Astra reviewed the [final local completion report](HF-01-local-completion-report.md) and
[checkpoint 22](../pilots/isbank-customer-demo.md#22-invoice-to-icmal-payer-continuity-and-local-plan-completion).
All L1-L9 local requirements are complete, including explicit invoice-to-batch payer
continuity, draft payer correction, compatible advisory references, operation-specific
invoice/batch authority, independent review and read-only customer proof. No local
implementation or verification backlog remains under this plan.

Final frozen-source billing application verification passed in **709.875s**. The earlier
737.155s run's single fixture-provenance failure and its test-only correction remain in the
report; focused maker/checker coverage subsequently passed in 18.080s. The report also records
190 unique frontend tests across 15 files (composed evidence), all eight TypeScript targets,
both affected builds, 129 maintained Go packages linted with zero issues, authenticated
native command/read/replay proofs, and the final read-only desktop/mobile rehearsal. These
are measured bounded results, not a full repository CI or universal IAM certification claim.

Owned isolated PostgreSQL56432 cleanup completed at 2026-10-14T11:18:39Z after checking its
workspace data path/PID, zero other clients and zero remaining test databases. Its listener
is gone; API8090 and UI5181 return HTTP200, and durable PostgreSQL5432 remains available.
Receipt: `tmp/customer-payer-rehearsal/cleanup.json`. Durable financial records and grants
were preserved; no production activation, deployment, commit or push occurred.

The backlog tables and contract amendments below are retained as the historical execution
plan. Their prospective or blocked wording describes the ordering at the time written and
is superseded by this final completion judgment. Genuine unresolved bank definitions,
source-to-consumer mappings and external operational gates remain explicitly recorded;
they do not constitute unfinished L1-L9 local work.

## Scope and established evidence

Continue the current HF-01 / selected Isbank local workflow to completion. Do not expand this
instruction into every unfinished increment in the master roadmap or full MEDIGAP parity.
Preserve the dirty working tree and the existing local demo records and running services.

[WP-HF-01](WP-HF-01-health-finance-policy.md), [HF-01.4 evidence](HF-01.4-local-evidence.md),
and reports 3j through 3o establish the implemented local capabilities: all nine scalar
consumers, independently activated period/carry-over and case-type grouping, generic monthly
count exceptions, immutable source references and command proof, authenticated synthetic
regular-count boundaries, and payer-scoped admission with server-derived lineage. ADR-024 is
Accepted as project architecture. Earlier Proposed/next-implementation wording in historical
checkpoints does not supersede this state.

The current demo has an existing Isbank payer and approved invoice-ready bank claim. The
presentation phase added safe invoice preparation/detail, batch membership, flexible domain /
currency / tenant-date creation and institution review. Its 126 scoped frontend tests and
read-only browser rehearsal are existing evidence, not evidence for the remaining changes.
Batch creation still explicitly omits the optional payer. Consequently that UI cannot yet
create the named-payer batch needed by the selected bank workflow.

## Completion backlog

| Slice | Owner and dependencies | Required outcome and acceptance |
|---|---|---|
| L1: billing payer context | Sol implementation; Astra contract review before broadening scope | Provide a narrowly scoped server-supported way for the authorized provider billing user to obtain/select valid payer IDs and display names. Reuse an existing purpose-limited surface if it satisfies the contract; otherwise add a billing-context read endpoint. The general organization directory requires `organization.read`, absent from `billing.a`: do not grant it or proxy unrestricted directory contents. Freeze the eligibility source and required permission before coding; use established provider billing relationships/context, not an invented bank-name match. Never hard-code Isbank or a demo UUID. |
| L2: payer-aware creation and continuity | Sol implementation after L1 response/auth contract is fixed; may prepare UI tests while L1 proceeds | Extend `BatchNew` in provider `BatchPage.tsx` with an explicit named-payer choice and the explicit existing tenant/unnamed option. Include the selected `payerOrganizationId` in create payload and preserve it in the captured retry/receipt identity. No implicit first-option or Isbank default. Clear or invalidate the choice on actor, tenant, grant or provider change; discard late option responses. Invalidate selection from an obsolete client context; server command validation remains authoritative. Detail, candidate filtering and institution review must retain/display the actual header payer so named and unnamed batches cannot be confused. Keep existing domain/currency/date flexibility and create-only semantics. |
| L3: server and UI acceptance | Independent Sol review after L1/L2; owner fixes findings | Verify named/null payer behavior through actual server contracts and scoped frontend tests. Include unauthorized, cross-tenant/provider inputs and established SPONSOR-payer compatibility; context loss/revocation, stale options, late responses, duplicate create/retry and stored-result authority; existing batch grouping and membership rejection for different payers. Establish server validation for supplied payer IDs; a client picker alone is insufficient. Run focused affected Go/native PostgreSQL tests if server behavior changes, API generation/no-drift if contracts change, affected frontend aggregate, typechecks/build and scoped lint/format. Broaden tests only for concrete changed risks or failures. |
| L4: read-only integrated rehearsal | Owner after verified implementation | Under existing local billing credentials, prove the real payer choice loads and can be selected at desktop/mobile widths without directory privilege, overflow or page errors. Inspect existing batch/detail/review context. Do not create a bank invoice/batch or manufacture 50 invoices in the durable demo database merely for proof. Actual named-payer command writes and boundary cases belong in isolated test fixtures; distinguish them from the read-only browser evidence. |
| L5: truthful closeout | Luna bounded documentation after L3/L4 receipts; owner acceptance | Update the WP, roadmap current header, demo guide/checkpoint and pilot status with measured payer-aware capability and exact evidence. Reconcile stale current-summary claims (including ADR Proposed and already-delivered monthly/admission capability); preserve historical failures as history. State local completion separately from full MEDIGAP mapping and external acceptance. Do not close HF-01 globally or claim a bank rule activated from UI selection. |

L1 contract decision must document why every returned payer is visible to the requesting
provider in the active tenant, the minimal output fields, pagination/search behavior if
needed, and how create validates the same meaning. If the only safe current relationship
source excludes a named payer, expose the limitation precisely; do not silently widen access.
The already-authorized bank selection is not a reason to request permission again for this
reversible implementation.

No new durable financial fixtures, role grants, production activation, deployment, commit or
push are part of these slices. Preserve the running local API/UI and durable PostgreSQL.
Use isolated temporary fixtures only when necessary for actual command/security verification;
never repurpose the durable database as a synthetic institution acceptance environment.

## Definitions that genuinely remain open

The PDF revision 1.9 remains the accepted project baseline, with its pinned source identity
and page references. Regular 50–100 invoice counts and inpatient backdate 10 / future 0 are
accepted baseline values. Later user interpretations remain provisional, source-checkable
evidence; do not treat them as a new complete bank contract.

The generic monthly exception is already implemented. Bank binding still requires precise
meaning for formed invoices, date/status population, unbatched/replaced/cancelled records,
month-close versus command snapshot, minimum/maximum waiver, mixed months and repeated batches.
MEDIGAP A/Y/G and institution treatment classifications remain unverified mappings. These
prevent bank-specific activation of those semantics, not completion of L1–L5. Never invent
these definitions, rename internal case types to A/Y/G, or fabricate durable 50-invoice data.

The [rule catalogue](../pilots/isbank-rule-catalogue.md) deliberately retains partial, missing
and mapping-needed rows for service cards, report types, fiscal numbering, print outputs,
practitioner data and portal workflow equivalence. They are a source-coverage backlog, not
implicitly authorized implementations with settled requirements. Preserve their exact
unsupported cases and dependencies; full MEDIGAP coverage needs a separately executable
consumer contract and acceptance examples for each row.

External operational gates remain institution acceptance, production scope/effective-date
binding, authorized live operators, deployment, live policy activation and actual calendar
transition governance. The local Isbank representative binding already exists and must not
be described as wholly absent. Its existence does not establish a production contract or
permission to mutate it during this continuation.

## Local completion definition

L1–L5 are complete only when named-payer and tenant/unnamed batch creation are supported with
server-authoritative scope checks, independent review findings are resolved, measured scoped
checks and read-only integrated proof are recorded, and current documentation matches those
results. At that point report this local plan complete and enumerate the genuine unresolved
business/operational gates. Do not present completion of one UI rehearsal as completion of
an unimplemented payer workflow, and do not leave local work queued behind external approval
that it does not require.

## L1 frozen compatibility contract (2026-10-14)

This section supersedes the L1 row's open source-selection question and any suggestion that
only `PAYER` relationship rows may be supplied to `CreateBatch`. Inspection found existing
contract tests using a `SPONSOR` relationship as payer (`contracthandler_test.go`, line 76);
manual invoice/batch commands also support contractless tenant relationships. A new picker
must not silently change those established command semantics.

- Add a purpose-limited `GET /batches/payer-options?providerOrganizationId=...` read surface
  under the existing `batch.create` authority, with current session/tenant/provider scope
  checks. It supplies creation reference choices, not organization directory access.
- Derive advisory choices from the selected provider's existing billing context: its own
  invoices, provider contracts, and provider claims linked through authoritative program
  lineage to a payer. Each branch must be constrained to the current tenant and provider;
  preserve module boundaries where a module-owned port is needed. Confirm the existing
  representative bank claim/program is discoverable through this relation.
- Return only the tenant-organization relationship ID and display name. Deduplicate the
  union, use stable bounded pagination, and retain the existing frontend context/revocation
  safeguards. Do not expose tax identity, identifiers, global directory IDs, full organization
  rows, unrelated providers' records or financial details.
- Do not filter by `PAYER` role, ACTIVE status, today's date or an invented contract-required
  condition. Historical obligations and established SPONSOR payer usage remain supported.
  Lookup is an advisory set of already known provider-context references, not an exhaustive
  list of all possible institutions or an authorization allowlist.
- Independently validate a non-null create payer as an existing relationship in the active
  tenant. Preserve the current provider-scope gate and explicit null/tenant-payer behavior.
  Unknown and cross-tenant values receive the same safe application error (422 if consistent
  with the existing problem contract), rather than leaking a database foreign-key failure.
  Do not require membership in the advisory lookup, a specific relationship role, current
  active status, a contract or prior invoice. Do not modify invoice behavior in this slice.
- The UI must not imply that an empty advisory result means no payer exists. Show that no
  known payer choices were found for this provider, retain the explicit tenant/unnamed choice,
  and do not silently default to it or fabricate a bank entry. Selecting a listed payer
  carries its actual relationship ID; institution names are never authorization evidence.

Required compatibility tests include a SPONSOR used as payer, a legitimate same-tenant
contractless payer absent from advisory options, a historical/inactive referenced payer,
null payer, unknown/cross-tenant payer, provider-scope denial, and duplicate union matches.
The server must accept the established valid command cases even where the advisory picker
has no matching row. Test the real bank-context projection read without adding durable data.


## L1 operation-specific authority amendment (2026-10-14)

Root reproduced a blocking mixed-grant defect through the authenticated router: a caller
with `batch.create` for provider A and `invoice.read` for provider B could list payer options
and create a batch for B. Flattened permission and scope unions do not retain which grant
provides authority. Conversely, a valid tenant-wide create grant must not be narrowed by an
unrelated organization-scoped read grant.

Freeze a bounded repair: add per-permission scope provenance to `identity.RequestContext`,
constructed from the same currently valid, app-filtered grants already resolved by the
Authorizer. Preserve existing flattened fields for unchanged consumers. Use the new scoped
authority only in payer-options, `CreateBatch`, and the stored create-result replay gate.
Do not implement a billing-owned duplicate IAM SQL resolver or broaden this slice into an
all-module authorization rewrite.

For `batch.create`, a well-formed TENANT grant authorizes the current tenant's validated
provider; an ORGANIZATION grant authorizes only its exact nonzero provider relationship ID.
Permission and scope must come from the same eligible grant. PERSON, unsupported scope types,
malformed scope IDs and absent provenance confer no authority. The current app lens remains
binding: AppAny may consider its eligible grants, while provider/backoffice/member requests
retain the existing app filtering. Recheck current authority on every HTTP request including
idempotent replay before returning a stored result.

Production API/human requests must fail closed when provenance is missing. Do not silently
fall back to flattened scopes merely because a map is nil, or grant blanket authority to
ActorSystem. Preserve legitimate internal/test behavior by explicit trusted context/fixture
construction carrying the appropriate permission-scoped authority; adjust relevant fixture
helpers rather than weakening the API gate. Keep provider existence and tenant membership
validation independent of authorization. The owner must inspect any real internal producer
before changing its construction, and avoid speculative bypasses for callers that do not exist.

Backend implementation owner: Sol. Root owns authenticated native regression proof and final
integration; independent review checks the shared identity projection and three consumers.
Required tests: create-A/read-B refuses options/create/replay for B; tenant-create/read-B
allows A under the correct app; malformed/unsupported/PERSON scope fails closed; missing
provenance fails closed; wrong app does not borrow authority; expiry/revocation prevents replay;
valid organization authority and trusted explicit fixtures continue working. Use isolated
native fixtures only. No durable financial writes or role changes are needed.

## Invoice-to-batch continuity extension (2026-10-14)

L1-L5 alone are not sufficient local completion. Owner inspection found `InvoiceNew` omits
`payerOrganizationId` from creation and the editable invoice header also has no payer choice.
An invoice made from the approved bank claim therefore remains tenant/unnamed and cannot be
added to a named-bank batch, because existing server membership rules require equal payer.
This is an implementable continuity gap, not an unresolved bank-policy definition.

Extend the completion definition with L6-L8 below. Do not close the plan after only the
batch picker or its successful read-only rehearsal.

| Slice | Owner and dependencies | Required outcome and acceptance |
|---|---|---|
| L6: invoice payer context and command authority | Sol backend; reuse established projection and identity helper | Add `GET /invoices/payer-options?providerOrganizationId=...` under `invoice.manage`, returning the same minimal advisory provider-context projection and pagination as the batch surface. Apply operation-specific `invoice.manage` scope checks to this lookup, `CreateInvoice`, editable header patch and their stored-result replay gates. Preserve same-tenant relationship compatibility, including SPONSOR, historical and contractless values. Unknown/cross-tenant supplied payer values receive safe application errors. No unrelated invoice/claim/financial authorization rewrite. |
| L7: explicit invoice creation and draft correction | Sol frontend after L6 contract; independent Sol review | Add explicit named/tenant-unnamed payer selection to `InvoiceNew` and the existing editable DRAFT header form using existing create/patch payer fields. Handle changing named payer and clearing to null according to the actual patch wire contract; do not confuse omission with clearing. Existing submitted/terminal headers remain read-only. Show actual persisted/captured payer in header and creation receipt. Preserve exact amounts and allocations, selected-source identities, date semantics, base ETag, shared mutation lock, dirty/submit guards, conflict discard/reload, captured retry body and late-context protection. |
| L8: integrated evidence and current status | Root verification; Luna documentation after receipts | Prove named invoice creation, named/null draft patch and compatible batch membership in isolated command fixtures; reject mismatched payer membership. Verify option loading and named selection in the real local UI without saving durable financial records. Extend desktop/mobile review and scoped tests to invoice creation/detail plus existing batch flows. Update local completion evidence and presentation instructions to cover the complete explicit invoice-to-batch payer path. |

Freeze the following semantic boundary: payer choice is explicit. Program/claim lineage may
supply advisory option references, but it does not automatically set the invoice payer and
this change adds no new claim-allocation-to-payer constraint. Do not infer a bank contract,
change fiscal/manual invoice meaning, issue a fiscal document, alter amounts or substitute
selected claim sources. Existing server payer-equality enforcement at batch membership remains
authoritative. Existing header lifecycle rules remain authoritative: this slice enables the
already-supported draft field, not edits to submitted/terminal invoices.

Reuse `CanActForOrganization` or the established additive operation-specific helper rather
than recreating permission/scope unions. Require the same eligible grant to carry
`invoice.manage` and the applicable TENANT/ORGANIZATION scope. PERSON/unsupported/malformed
scope and absent API provenance fail closed; app filtering remains intact. Explicit trusted
fixture constructors may carry authority. Patch replay must recheck current permission and
provider scope before returning an old result, just as create replay does.

Required tests include named/null creation; a selected bank claim retained exactly while
payer is explicitly selected; named-to-named and named-to-null DRAFT patch with correct wire
semantics; stale ETag retaining edits; dirty header preventing submit; permission/provider/
actor/tenant change during options, patch, replay and creation; late option/mutation responses;
create-only receipt preserving the original payer; cross-tenant/unknown payer rejection;
SPONSOR and contractless compatibility; mixed-grant manage-A/read-B denial and tenant-manage
with unrelated read-B acceptance under the correct app. In isolated fixtures create the
named invoice and batch, exercise required existing invoice readiness transitions, and prove
membership accepts equal payer and rejects different/null payer. Do not bypass financial
lifecycle prerequisites or fabricate 50 durable invoices to obtain a submission demo.

Final local completion now requires L1-L8, resolved material findings, measured affected
checks, truthful command-versus-read-only evidence, and documentation describing the actual
invoice-to-batch flow. Monthly bank definitions and external operational gates remain as
recorded above; this extension neither resolves nor needs them.

## L9: finish operation-specific authority within invoice and batch workflows

Local closeout remains blocked until this bounded security continuation is complete. After
L6-L8, owner inspection identified the same demonstrated permission/scope union defect in
remaining invoice allocation/submit/cancel and batch membership/submit/review operations and
reads. Correct payer selection does not make a workflow safe if unrelated read grants can
still confer financial command authority. This is the same concrete defect within the work
being completed, not an expansion into an all-repository audit.

Sol implementation must inventory invoice and batch entry points and replace their remaining
flattened provider-scope checks/query scopes with the established operation-specific helper.
Cover applicable invoice/batch mutations, stored-result replay gates, object/list/candidate
reads, and review reads/commands. Resolve each route's existing required permission exactly;
do not invent a single manage permission for every action, require a read grant for an
otherwise authorized command, or use a mutation permission to widen independent read access.
Internal command queries retain the command's scoped authority and existing source-lineage,
tenant, payer, state, row-version and financial invariants. Cross-module settlement,
reimbursement, health and program operations remain outside this migration.

Preserve well-formed same-grant TENANT or exact ORGANIZATION authorization, including correct
app filtering; unrelated scopes must neither widen organization grants nor narrow tenant
ones. Unsupported/PERSON/malformed scope and missing API provenance fail closed. Explicitly
populate per-permission authority in trusted fixture constructors for permissions those
fixtures actually grant, rather than adding a flattened-scope fallback or blanket system
bypass. Do not change grant records, domain transitions or financial fixtures in the durable
demo environment. Document any actual system caller touched and its explicit authority.

Independent native authenticated regression must demonstrate that mixed grants cannot read
or mutate provider B using mutation authority held only for A. Include invoice allocations,
submit/cancel, batch membership/submit/review, stored-result replay after scope revocation,
object/list/candidate reads, tenant-wide authority with unrelated narrower grants and app-lens
isolation. Assert no unauthorized state, allocation/membership, ledger, audit-success, outbox
or work-item effect as applicable, rather than checking only response codes. Preserve valid
ORG/tenant cases and current terminal-state, ETag and financial safeguards. Use isolated
fixtures; run the affected package checks and required regression once after material fixes,
recording exact current results without reusing earlier suite counts as later evidence.

Root integrates and verifies; independent Sol review checks the operation inventory and
negative command/read proof. Final documentation must distinguish this completed invoice/
batch repair from untouched modules and must not claim universal IAM certification.

The local completion criterion is now L1-L9, including this same-defect continuation and any
material findings in its bounded review. External bank semantics and operational acceptance
remain separate. A known authorization bypass in the completed invoice/batch flow must not
be relabeled as an unverified external gate or omitted from closeout.


