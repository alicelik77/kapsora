# Fiscal demo authority decision - 2026-11-12

Status: Astra architecture decision; no implementation. This narrowly corrects the earlier mock/response plan's assumption that a provider ORGANIZATION grant can authorize a backoffice request. It does not reopen completed mailbox/XML/candidate behavior.

## Decision: retain app isolation, use explicit tenant demo roles

`identity.AppOfScope` maps ORGANIZATION and PROVIDER_LOCATION to the provider app. `Grants.For`, correlated PermissionScopes and current-grant resolution remove those grants from backoffice. `CanActForOrganization` also accepts a valid TENANT grant. Therefore use **TENANT grants with narrow demo-only permission sets** for this backoffice simulator. Do not change `AppOfScope`, use `AppAny`, inject provider scopes, load unfiltered grants, or introduce a new general IAM scope merely for this slice.

This is tenant-wide fiscal simulator authority, not provider-scoped staff authority. Describe it accurately in the implementation/receipt. Persisted provider ownership, active-provider checks, document/source disclosure, catalogued synthetic provenance, tenant RLS and disabled-by-default runtime still apply. Requests cannot choose another tenant or bypass source ownership. Existing provider portal permissions retain their original app boundary. Per-provider backoffice delegation remains unimplemented; if subsequently required, it needs a separate IAM design rather than a claim that these TENANT grants provide it.

Create two non-system roles only in the exact panel demo tenant:

| Role | Actor | Exact additions |
| --- | --- | --- |
| `PANEL_FISCAL_MOCK_MAKER_V1` | pinned `financial.reviewer` actor | `fiscal.mock.manage`, `fiscal.mock.response.prepare`, `fiscal.signature.verify` |
| `PANEL_FISCAL_MOCK_CHECKER_V1` | pinned `payer.approver` actor | `fiscal.mock.manage`, `fiscal.mock.response.approve`, `fiscal.edocument.read`, `document.read` |

Checker needs those two read additions: current PAYER_APPROVER has `fiscal.response.send` but neither fiscal inbox read nor document read. They are an explicit tenant-wide demo evidence-read addition; protected/linked-source checks still enforce their other permissions. Do not grant checker invoice.manage/import/upload, response.prepare, signature.verify, or all FINANCIAL_REVIEWER permissions. Do not treat existing `fiscal.response.send` as the new mock approval permission. Maker continues relying on its existing read/import/upload grants; bootstrap must not replenish them. No changes to system role templates or production FINANCIAL_REVIEWER/PAYER_APPROVER.

**Pre-publication amendment:** V1 is implemented/tested but unpublished. Add `fiscal.signature.verify` only to its maker manifest and required-permission prerequisites, and regenerate the expected manifest digest/tests. Signed fixture capability/download and verification execution remain maker-only. Amend S2's API permission split explicitly: GET persisted signature evidence requires backoffice plus current `fiscal.edocument.read` and full source/retained-document disclosure; POST verification additionally requires `fiscal.signature.verify`. The checker can inspect evidence without running verification or downloading the verifier fixture catalog. Idempotent POST receipts retain the POST authority gate. Test these paths through the actual authorizer/router. Do not change signature engine/trust policy.

This amendment affects only first installation with no V1 marker. Any existing marker, including an isolated local test installation, still means no healing or permission augmentation; use a fresh isolated fixture database for updated-bootstrap proof. Do not delete/rewrite markers. Once V1 is published, future capability additions need a separate reviewed extension key. SLA permissions are not added here.

## One-time extension bootstrap (reserved migration 000095)

Add `internal/demo/panelfiscal.go`, focused native tests and a call from the existing explicitly configured panel-demo startup path. Change the COMPLETE early-return branch in `InitializePanelDemo` to invoke this extension, and also invoke it after a new installation becomes COMPLETE. Preserve credentials, original fixture version and all scenario records. Do not run from general migrations, general seeds, login handlers or ordinary API traffic. Startup must have the existing explicit panel-demo opt-in and enabled synthetic capability before applying the extension; this plan does not authorize deployment/env changes.

Migration 000095 creates an append-only `platform.panel_demo_extension` marker keyed by extension name/version, recording exact tenant, actor, membership, role and grant UUIDs, immutable permission-manifest hash and applied timestamp. Keep marker history independently of deletable access grants: no cascading deletion or FK that prevents grant revocation/deletion. App receives SELECT/INSERT only; use existing append-only guard. The migration creates the empty marker structure, not permissions/grants. 000092/93/94 remain reserved for response/SLA/signature respectively.

Implementation sequence, one transaction:

1. Serialize with a transaction advisory lock and lock/recheck the parent installation row. Require `COMPLETE`, supported fixture version, exact `panel_demo_actor` records for both usernames, matching actor IDs/issuer `kapsora`/identity_subject, active HUMAN actors and active memberships in the exact existing DEMO_A tenant. Actor IDs must differ. Tenant code alone, DEMO_ prefix, username alone or credentials alone are insufficient ownership evidence. Do not create actors, membership, tenant or passwords.
2. If the V1 marker already exists, **perform no permission, role or grant writes**, even when grants/roles/permissions are now absent, expired or revoked. Optional read-only drift reporting must not fail general application startup merely because an administrator revoked access. Authentication and current permissions remain authoritative. Parent/identity mismatch must never trigger recreation or repinning.
3. Before first application, verify maker's existing expected fiscal import/read/source/upload authority and both actors' existing designated tenant role grants are current. Missing baseline authority is a deliberate no-op/diagnostic, not permission to restore it. Require all enumerated permission codes to exist. If response permission migration is not installed yet, defer this whole extension; do not partly install V1.
4. Require both reserved role codes to be absent. If either already exists without the V1 marker, refuse adoption/reconciliation; report a bounded ownership conflict and write nothing. This avoids treating a modified/previously revoked role as a fresh install. Create both exact non-system roles, their enumerated permissions and TENANT grants with NULL scope_id. Record normal role/grant creation audit with a demo-extension reason, then insert the V1 marker and commit atomically. No `ON CONFLICT DO UPDATE` healing of role permissions or grants.
5. Any error rolls back roles, grants, audit and marker together. Crash before commit retries the whole transaction; crash after commit finds the marker and does nothing. A concurrent startup produces one committed extension. Future changes get a new reviewed extension key; they must not reissue V1's deleted grants.

Reuse audit and narrow role construction patterns from `healthfinancepolicyoperators.go`, but **do not reuse its re-grant-on-missing-current-grant behavior**: that routine recreates a grant when none is current, which violates restart preservation here. No application reset endpoint or startup marker deletion is permitted.

## Required tests and ownership

Sol owns `panelfiscal.go`, marker migration/tests and minimal panel call-site patch; root serializes migration allocation/shared startup wiring. Native migration tests cover empty production install, append-only marker and rollback. Bootstrap tests cover new/completed panel installation, concurrent calls, interrupted transaction, unsupported/incomplete parent, same-name unpinned actor, inactive/non-HUMAN actor, wrong tenant membership, missing baseline permission, occupied role code, absent response permissions and exact minimal role contents.

After successful bootstrap, separately expire/delete a grant, remove a role permission, suspend membership, and remove an otherwise deletable role; restart must not restore any of them. Assert no password, system-role, invoice, claim, allocation or payment mutation. Marker records survive grant deletion.

Use the actual authorizer/router for final scope tests: backoffice ORGANIZATION-only denied; provider app cannot call backoffice mock operations; correct TENANT maker can enroll/poll/prepare but cannot approve; checker can inspect/approve but cannot import/prepare; other tenant/source/protected document denied; fresh revocation denies cached receipt and next command. Tests built by directly synthesizing backoffice ORGANIZATION PermissionScopes do not establish deployable authorization. Preserve them only as lower-level helper tests if still relevant, with an explicit distinction from router evidence.
