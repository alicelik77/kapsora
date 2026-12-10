# I10-04 export authority plan

Date: 2026-10-15. Planning owner: Astra. Integration owner: root. Status: COMPLETE for this bounded local export authority slice.

## Purpose and release gate

Define a bounded authorization slice for report export creation, metadata reads and
downloads, including the direct document-export seam. The bounded slice is implemented and
locally verified; measured findings and evidence are recorded in the [export authority
report](I10-04-export-authority-report.md). Keep the completed settlement and reimbursement
slices intact; their reports and plans remain historical evidence.

## Authorization contract

| Operation | Permission and resource scope |
| --- | --- |
| Create export | `report.export`, valid `TENANT` scope or a named provider `ORGANIZATION` scope matching the stored report/provider. An omitted provider is tenant-only. |
| Sensitive export | `report.export.sensitive`, checked independently against the same resource scope. |
| Read metadata | `report.read`, scope matching the stored export. |
| List metadata | `report.read`, with authorized stored scope applied before pagination. |
| Download | `report.export` and `report.export.sensitive` as applicable, checked against the stored export scope. |

The four export operations are create, get, list and download. A claim's `mine`/`own`
filters may only narrow scope already granted; they cannot grant access to another person
or provider. Apply SQL authorization predicates before pagination. Missing or malformed
provenance and `PERSON` scope deny. Foreign or unknown export IDs return the same 404.
Command receipts do not require an additional `report.read` grant.

For stored create receipts and downloads, recheck the current resource grant after waiting
for any idempotency lock. An exact replay for a still-valid export preserves its original
URL and `expiresAt`, even if that URL has already expired; replay never regenerates a URL or
extends its TTL. An expired export denies both a cached receipt and direct document download.

For a fresh URL, set TTL to the minimum of the configured URL TTL and the export's remaining
lifetime; reject a nonpositive result. Revoking a grant does not promise to revoke a URL
already issued, which may remain usable until its TTL expires. Every new API request checks
current authority.

The direct document `EXPORT` path must verify an actual export-document relationship,
matching export scope, the same ACL, and export expiry. Apply the rule to existing rows as
well as newly created ones. A missing, malformed, unrelated, or expired link fails closed.

Preserve worker behavior, rendered CSV and watermarking, scan status, retention, audit, and
redelivery semantics. Do not introduce a separate authorization path for direct document
downloads.

## Work and acceptance

The independent authenticated regressions established the red behavior, then covered mixed
grants, the four operations, both stored receipts, metadata filtering before pagination,
replay and real PostgreSQL lock waiting, and direct document downloads with wrong links,
legacy rows, sensitive grants, expiry, output isolation, and duplicate-effect checks. The
runtime, query/SQL, gateway, document seam, and router changes completed the bounded contract
without a migration or public API change. Root completed affected suites, scoped vet and
lint, API build, sqlc no-drift verification, and local reload. Evidence and remaining
limitations are in the [report](I10-04-export-authority-report.md). Broader security review
and pilot admission remain outside this bounded slice.

## Explicit boundaries and follow-ups

No migration, public API change, bank policy, or external test was added in this slice.

Track these follow-ups separately from this completed slice:

- Clinical projection review across health, claim, and billing.
- Report reads and dashboard work, pending a metric contract decision.
- General document authority.
- Service-request provenance.

The clinical authority follow-up has its own [active plan](I10-04-clinical-authority-plan.md).

The completed settlement and reimbursement history remains preserved in the existing
[settlement plan](I10-04-settlement-authority-plan.md),
[reimbursement plan](I10-04-reimbursement-authority-plan.md), and their evidence reports.
