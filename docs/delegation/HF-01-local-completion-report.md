# HF-01 invoice-to-icmal local completion report

Date: 2026-10-14. Scope: Astra's [L1–L9 local plan](HF-01-remaining-local-plan.md).

**Local L1–L9 complete.** Astra’s final scope review identified no additional local gap.
This is not institutional acceptance or completion of every increment in the master roadmap.

## Delivered behavior

Provider invoice and icmal creation require an explicit named payer or explicit tenant/unnamed
choice. Both forms retain domain, currency and tenant-date behavior. The invoice keeps the
selected claim identities and exact approved amounts; no bank or program silently sets its
payer. DRAFT invoice headers can change payer or explicitly clear it with JSON null. Dirty
edits block submission; submitted and terminal headers remain read-only. Receipts and detail
views display the actual stored payer, preserving the ID when a name is unavailable.

The two billing reference endpoints return only tenant relationship IDs and display names
from the requesting provider's invoices, contracts and claim/program lineage. Results are
deduplicated and paginated. They require `invoice.manage` or `batch.create` respectively,
without organization-directory or contract-read privileges. These advisory choices are not
a command allowlist: same-tenant manual, historical and SPONSOR payers remain supported.
Unknown and cross-tenant supplied relationships produce the same safe reference error.

Invoice-to-icmal membership retains existing provider, payer, domain, currency, lifecycle,
allocation and row-version invariants. Isolated command proof creates and submits a valid
named invoice, accepts matching-payer membership and rejects a null/mismatched-payer batch.
The durable presentation database was not used for those financial command fixtures.

## Operation-specific authority

Authenticated requests now retain permission-to-scope provenance from currently valid,
app-filtered grants. A permission must come from the same eligible grant as a well-formed
TENANT scope or the exact nonzero ORGANIZATION relationship. Missing provenance, malformed
IDs, PERSON and unsupported scopes fail closed. Unrelated grants cannot widen an organization's
authority or narrow a genuine tenant-wide permission. No ActorSystem bypass or flattened-scope
fallback was introduced. Existing trusted billing test and demo-seeder contexts explicitly
carry only their requested permissions; the durable seeder was not executed.

| Surface | Exact permission |
|---|---|
| Invoice create/header/allocation/submit/cancel and their receipts | `invoice.manage` |
| Invoice object/list/version reads | `invoice.read` |
| Batch create/membership and their receipts | `batch.create` |
| Batch submit and receipt | `batch.submit` |
| Institution invoice decision/finalize and receipts | `batch.review` |
| Batch object/list/summary/candidate reads | `invoice.read` |

All affected stored-result wrappers reload current session/grants and check the resource
provider before returning a successful receipt. An authorized retry returns the original
result without re-executing a financial transition. Receipt hashing semantics remain
compatible. Settlement, payment, reimbursement, health and program authorization are outside
this bounded migration; this report does not certify universal IAM behavior.

Independent authenticated native tests cover mixed command-A/read-B and read-A/command-B
grants, unauthorized allocation/submit/cancel/membership/review/finalize, object/version/
summary/candidate reads and empty filtered lists. They compare invoice, allocation, batch,
membership, adjustment, successful billing audit, outbox and work-item state before/after
denied requests. Genuine A commands work without A read permission. After withdrawing A while
retaining the command permission for B, stored membership/cancel receipts return 404; restoring
A returns exact receipts without duplicate effects. Genuine TENANT reads work through AppAny
and cannot be borrowed through the provider app lens. Other authenticated tests cover create,
header patch, revoked permissions and wrong-app behavior.

## Measured verification

- Frontend: **190 unique tests in 15 files**: provider 95/8, backoffice 47/4, API client 48/3.
  Provider evidence is composed from seven passing files and the final 22-test M7 retry after
  its two older fixtures were updated to make the now-required explicit payer choice. Initial
  five-second timeout attempts under host contention are not counted as passing evidence;
  serialized checks use a 15-second test timeout without weakening assertions.
- All eight workspace TypeScript targets, provider and backoffice production builds,
  affected ESLint and Prettier checks pass. Existing bundle-size advisories remain.
- Current authenticated API/identity/billing HTTP scoped aggregate passes: cmd/api 53.062s,
  identity application 39.876s, identity HTTP 39.910s and billing HTTP 0.315s. The strengthened
  independent operation isolation test also passed separately in 6.103s.
- L9 affected native application set passed in 60.731s. The full billing application package
  passed in 709.875s; the mixed-grant regression also passed separately
  in 9.702s. The earlier full package pass (546.566s) preceded the final
  authority changes and is not represented as final-source coverage.
- The first L9 full-package run exited with one failure after 737.155s: an existing
  maker/checker test added `batch.review` permission without its matching scope provenance.
  Its fixture now explicitly grants review for the provider; the maker/checker assertion
  remains intact. The focused maker/checker, threshold and pending-decision retry passed
  in 18.080s. Runtime code did not change for this correction; the full package was rerun.
- Affected Go vet, pinned lint across all 129 maintained packages (zero issues), gofmt and scoped diff checks pass. API/Go/SQLC/TS
  payer generation was repeated without drift; no subsequent L9 contract change was needed.
  Spectral reports zero errors and 11 existing warnings. Full repository CI is not claimed.

Independent Sol reviews found no remaining material frontend or L9 backend finding. The root
owner separately reproduced and repaired mixed-grant scope borrowing, stored-create receipt
disclosure after revocation, and foreign-header existence disclosure before accepting the work.

## Read-only customer rehearsal

The final running-stack payer proof passed at **2026-10-14T10:55:54.814Z** (13:55 Istanbul),
using existing `billing.a` privileges. The bank payer came from the real program relationship,
not a production-code name match or fixed UUID. Two minimal choices were verified across two
API pages. InvoiceNew displayed the saved bank claim alone at 2,000 TRY, selected İş Bankası
and HEALTH/TRY, and retained blank fiscal fields with Save unavailable. The existing generic
`DEMO-0001` retained its separate Demo Ödeyici Sigorta A.Ş. payer; changing it to unnamed blocked
Submit and restoring the saved choice removed the dirty state, without saving. Named and
explicit unnamed icmal choices and the existing stored payer label were inspected.

Desktop 1440 px and mobile 390 px proofs have no business mutation requests, page errors,
forbidden directory reads or failed business reads. Claims, invoices, batches, readiness,
program and bank rights snapshots remained unchanged. The full role-ordered rehearsal passed
at 10:55:34.401Z and links fresh member, invoice-preparation, draft-edit and membership proofs.
The administrator proof at 10:53:49.830Z confirms the existing ACTIVE program and PUBLISHED
plan/tariff, unchanged. A refresh initially encountered the login rate limiter (429); the
later retry passed without changing rate limits or credentials. The HTML guide renders at
desktop/mobile widths without overflow or page errors, with 14 local presentation links.

The subsequent guided walkthrough corrected presentation wording: forms use HEALTH
(Sağlık), the representative entitlement unit is NIGHT (20 nights), payer changes belong
to the DRAFT invoice header, and the existing empty batch preview selects then clears
DEMO-0002. Its Submit button starts disabled; this preview does not prove a clean-to-dirty
button transition. These guide corrections did not change application code or demo records.

Local receipts/screenshots are under `tmp/customer-payer-rehearsal`,
`tmp/customer-rehearsal`, `tmp/customer-admin-rehearsal` and their linked companion directories.
Use the [presentation runbook](../runbooks/customer-demo.md) and
`scripts/demo/KAPSORA-Demo-Rehberi.html` for the 10–15 minute walkthrough.

## Genuine remaining gates

The PDF revision 1.9 remains the accepted source baseline, with changeable/versioned rules.
Existing local 50–100 regular counts and admission backdate 10/future 0 remain accepted baseline
values. Generic monthly exception and other bounded HF-01 consumers are already implemented;
bank binding still requires source-backed definitions for invoice population/date/status,
month close, repeated batches and minimum/maximum waivers. MEDIGAP A/Y/G and institution
treatment mappings remain unverified. The [rule catalogue](../pilots/isbank-rule-catalogue.md)
retains partial/missing service-card, report, fiscal, print and practitioner mappings.

The selected bank relationship and representative local program already exist. Their existence
does not establish a production contract, bank acceptance or production rule activation.
Institution acceptance, live operators, production scope/effective dates, deployment and
calendar-transition governance remain external gates. No bank invoice issuance, durable bank
icmal submission, payment, production activation, commit or push is claimed.

## Final package and cleanup record

Full billing application package PASS in 709.875s on the frozen implementation; no material
review finding remains. The owned PostgreSQL56432 data path/PID were checked, other client
backends and remaining test databases were zero, and pg_ctl stopped that instance. Port56432
has no listener. API8090 readiness and UI5181 return HTTP200; durable PostgreSQL5432 and its
existing data are preserved. Cleanup receipt: tmp/customer-payer-rehearsal/cleanup.json.

## Customer launcher follow-up (2026-10-15)

After the L1-L9 completion above, the customer launcher received a separate startup reliability
follow-up. API readiness now follows `.env` `KAPSORA_HTTP_ADDR` (this workspace uses `:8090`;
the application default is `:8080`). Warm reuse requires ready endpoints and verified ownership
of every required app-port listener by the workspace Job Object. Foreign or unverifiable
listeners are reported and left untouched. On app startup timeout, or a late foreign listener,
the launcher stops only its newly started run when its supervisor PID and creation time match;
an unverified run is left alone. A native dependency startup timeout can leave services already
started by the helper running.

Frozen-source `demo-launcher.tests.ps1` flow coverage and `demo-launcher-process.tests.ps1`
passed; the process suite took 5.659s and covered own/other/stale process creation identity,
supervisor matching, validated manifests, owned/foreign/missing-PID listeners and cleanup
limited to the fresh supervisor and child. `dev-shutdown.tests.ps1` passed Down, Signal and
Early modes; all six owned children were cleaned up and the unrelated process remained.

A fresh cold `Start-CustomerDemo.ps1 -NoOpen` launch then exited 0 through the normal native and
application helpers. At **2026-10-14T22:22:45.8753528Z** (2026-10-15 01:22 Istanbul), its receipt
recorded PostgreSQL, MinIO, Clamd, Mailpit, API, Admin, Provider and Member ready, with app
listener ownership verified. A second warm launch exited 0 in **3.723s**; all eight listener
PIDs matched the cold-run snapshot. Receipt: `tmp/customer-launcher-20261015/receipt.json`.
Logs: `tools/run/demo-native-up-20261014T222136612.out.log` and `.err.log`, plus
`tools/run/demo-dev-up-20261014T222159056.out.log` and `.err.log`.

This was startup/readiness evidence only. No authenticated UI walkthrough or manual customer
demo was performed; the user-facing demo is deferred to the morning. No before/after database
comparison was made, so unchanged database state is not established. Full-repository CI,
institution acceptance, production activation, invoice, batch or payment are not claimed.
