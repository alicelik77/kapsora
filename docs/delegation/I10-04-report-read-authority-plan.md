# I10-04 reporting read authority plan

Date: 2026-10-15. Planning owner: Astra. Integration owner: root.
Status: COMPLETE for the bounded local implementation, verification and shared lifecycle closeout. See the [final report](I10-04-report-read-authority-report.md). Broader security review remains open.

## Purpose and release gate

This is the accepted finite local security package after the clinical authority slice.
It covers permission-specific resource authority for four reporting GET operations and
preserves the existing provider dashboard. Start after clinical implementation/review and
shared-source integration are ready; do not relabel the current work package until then.

No source finding below is represented as authenticated reproduction or a passing test.
Establish red behavior before implementation and record measured results afterward.

## Exact operation boundary

| Operation | Route |
| --- | --- |
| `getProviderStatement` | `GET /api/v1/providers/{providerId}/statement` |
| `listReconciliationRuns` | `GET /api/v1/reconciliation-runs` |
| `getReconciliationRun` | `GET /api/v1/reconciliation-runs/{runId}` |
| `getOperationsDashboard` | `GET /api/v1/operations/dashboard` |

There is no public reconciliation-create command in this contract. The internal `Reconcile`
scheduler remains unchanged. No command, mutation or stored command receipt is added to this
slice. Completed export, settlement and reimbursement authority behavior stays outside it.

## Source evidence and established contract

- `internal/report/application/statement.go`, `reconcile.go` and `dashboard.go` use the
  flattened `scopeOf(rc)` from `ports.go`, rather than the provenance of `report.read`.
- The completed export slice supplies `internal/report/authority.For(rc, authority.Read)`.
  It recognizes valid TENANT and ORGANIZATION provenance and denies malformed or unsupported
  scopes; reuse that existing rule rather than inventing a second authority model.
- `api/openapi/kapsora-v1.yaml` describes `listReconciliationRuns` as exposing only a
  provider's own PROVIDER runs to organization-scoped callers, never tenant-wide runs.
- The dashboard description at approximately line 15376 explicitly supports provider-scoped
  readers and states that its reimbursement figure is zero for a provider.
- `TestDashboardIsBoundedByTheCallersProviderScope` in
  `internal/report/application/dashboard_test.go` expects a provider dashboard.
  `PROVIDER_BILLING` holds `report.read`; the API router has no backoffice-only dashboard gate.
- `DashboardReimbursementsAwaitingDecision` in `db/queries/report.sql` currently queries the
  whole tenant without a provider predicate. Both native service and report mock call it or
  compute equivalent figures for provider readers, contrary to the explicit zero rule.
- `DashboardBatchesAwaitingReview` scopes batch totals, but its `oldest_sla_due_at` subquery
  reads the tenant's whole review queue. A foreign provider's timestamp can accompany a
  scoped count. This needs authenticated reproduction and a focused timestamp regression.
- `DashboardWorkItemsPastSla` is intentionally a tenant-wide aggregate over every queue.
  It has no generic provider-ownership rule. The visibility clarification below is a new
  bounded integration decision, not proof that an unspecified aggregate was already a
  documented vulnerability.

Relevant contracts: [WP-I7-05](WP-I7-05-reconciliation-reports-and-exports.md), current
OpenAPI, report application tests, and `identity.RequestContext.PermissionScopes`.

## Permission and resource contract

All four reads use only the app-eligible grants carrying `report.read`. Unrelated permission
scopes cannot widen them. Missing permission or provenance, malformed tenant scope,
empty/zero organization scope, PERSON and unsupported scopes fail closed.

| Surface | Required behavior |
| --- | --- |
| Provider statement | Exact named provider covered by `report.read`; retain existing `REPORT_PROVIDER_SCOPE` refusal for an explicitly unauthorized provider. |
| Reconciliation detail | Valid tenant authority or matching provider authority; a foreign provider or tenant-wide run under organization-only authority is not found, including embedded differences. |
| Reconciliation list | Apply resource authority before pagination; request filters only narrow. Organization-only callers never receive tenant-wide runs. |
| Dashboard claims/aging/batches/settlements | Counts, sums and associated timestamps use only providers covered by `report.read`. |
| Dashboard reimbursement | Organization-only projection has count `0`, requested total `"0"`, and no oldest timestamp, as already required by OpenAPI. Tenant authority retains the existing query and figures. |

A genuine valid TENANT `report.read` grant authorizes the tenant projection even when the
same request also carries organization scopes. A tenant grant on `report.export` or another
permission does not. Preserve existing response shapes, decimal arithmetic, status/date
filters, currency behavior, refusal codes and statement-read audit behavior.

For batch SLA, restrict the organization path to work items linked to an authorized batch
through the established BATCH aggregate identity and relevant review queue. Do not infer
provider ownership from an arbitrary work-item UUID. Preserve the tenant path's existing
meaning. Test the timestamp independently of the batch count, including no qualifying batch.

## Adopted overall-SLA visibility clarification

Root explicitly adopted the following implementation visibility clarification within the
authorized local security work on 2026-10-15. It is not a user-confirmed business requirement
and must not be described as one.

- Valid TENANT `report.read` retains the existing `workItemsPastSla` aggregate over every
  queue, with its current count and oldest due timestamp.
- Organization-only `report.read` receives `workItemsPastSla.itemCount = 0` and no oldest
  timestamp. A provider-owned overall SLA metric is unavailable in the current contract;
  this response does not assert that the tenant has no overdue work.
- Keep provider dashboard access and all its authorized provider figures. Do not deny the
  whole endpoint or create an aggregate by joining selected work-item types.
- Do not add a `worklist.read` prerequisite: existing report-only tenant readers retain
  their figures, while the UI independently guards worklist navigation.

During implementation, update the OpenAPI dashboard description to explain this provider
projection explicitly. This is a description/visibility clarification with no schema or
new numeric-policy change. A future meaningful provider-owned SLA figure requires its own
product definition of ownership and included work types; it is outside this package.

## Independent red/green acceptance

Use authenticated sessions, two providers, two tenants, and mixed operation-specific grants.
Keep all fixtures synthetic and on the root-owned disposable database. Seed distinguishable
amounts and timestamps, including an earlier foreign-provider review due time.

1. Reproduce a statement or reconciliation read whose flattened scopes include provider B,
   while `report.read` covers only A; require refusal or omission after correction.
2. A genuine TENANT `report.read` sees both providers and tenant runs. An unrelated tenant
   grant does not widen an organization-only report grant.
3. Statement numbers and reconciliation embedded differences remain exact; foreign runs
   are 404 and lists reveal no foreign rows, including through filters.
4. Authority precedes pagination, including tenant-wide and foreign-provider runs
   interleaved between authorized rows.
5. Dashboard provider counts, sums and timestamps exclude foreign-provider data.
   Specifically reproduce the batch oldest-SLA leakage and test an empty authorized batch set.
6. Provider reimbursement stays zero/no oldest even when that provider is named on a
   reimbursement. Tenant reimbursement figures retain their established values.
7. Exercise the adopted overall-SLA visibility rule: tenant values unchanged;
   organization-only count zero/no oldest. This is clarification acceptance, not a claim
   that a previously explicit provider-SLA definition was violated.
8. Report-only tenant readers retain figures without unrelated claim/worklist permissions.
9. Missing/malformed provenance, PERSON, unsupported scope and cross-app selection cannot
   become tenant authority. Changing an unrelated permission cannot change report results.
10. No financial, reconciliation, export or outbox mutation occurs. Preserve the existing
    statement-read audit event; do not describe these GETs as having no audit effects.
11. Keep native and report-mock behavior aligned for the changed provider projection and
    authority checks, with focused mock regressions.

## Ownership and verification

- Independent Sol owns the new authenticated reporting-read authority regression, the red
  reproduction and independent final retest.
- Implementation Sol owns the four application read paths, resource predicates, necessary
  SQL/repository/generated changes, OpenAPI description clarification, and mock authority
  changes that require substantial reasoning.
- Root owns integration, shared-source coordination, query generation/no-drift verification,
  disposable database lifecycle, final affected checks and evidence review.
- Luna may perform a bounded mock or documentation edit only when the authority contract and
  helper are already established; do not assign unresolved scope design as routine work.

Run affected report application/domain/repository/HTTP and authority tests, authenticated
`cmd/api` regressions, scoped vet, pinned lint and API build. If SQL changes, regenerate sqlc
and verify no drift. Run focused report mock tests and applicable frontend typechecks/lint
for changed mock files. Validate the OpenAPI description change with the existing contract
checks. No manual/browser rehearsal is required for this local slice.

## Exclusions and next boundaries

No new role grants, monetary or calendar rules, API schema, database migration, financial
command, scheduler trigger, export/receipt change, durable data change, policy activation,
deployment, load/recovery exercise or external test belongs to this package. Manual screens
remain deferred. The existing authorization decisions for export documents remain frozen.

After this bounded slice, useful local I10-04 work remains: non-export document resource/link
authority; health/claim base command scope defects excluded from clinical projection closure;
service-request/authorization provider provenance; health access-log scope and report-type
inference review; and authenticated session/CSRF/step-up/replay review. These are candidates
for evidence-led bounded plans, not claims of already reproduced defects.

External penetration testing still requires its named owner, target and window. Customer
import/webhook acceptance requires source/consumer contracts, and pilot admission requires
named participants and evidence. These external gates do not prevent the local work above.
This plan claims no broad security completion, pilot admission or institutional acceptance.
