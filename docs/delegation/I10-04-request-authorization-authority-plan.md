# I10-04 service request and authorization authority plan

Date: 2026-10-15. Planning owner: Astra. Integration owner: root.
Status: COMPLETE LOCALLY. The finite request/authorization package and bounded booking-withdrawal correction passed composed local acceptance. See the [completion report](I10-04-request-authorization-authority-report.md). This is not full WP-I10-04 acceptance or a single full-green run.

## Finite package and source evidence

Complete permission-specific authority and successful receipt replay for service requests, authorizations, fulfilments and voucher redemption: 25 HTTP routes (eight reads, seventeen writes), fourteen existing idempotency command codes, and the delegated seams needed to preserve inpatient and booking workflows. Preserve completed person, clinical, case, report/stay, claim, lineage and financial controls.

Do not start runtime work before root closes the preceding source freeze. No institution-policy/public API change, migration, durable seed, live financial action, deployment, commit or push is proposed. Root owns service/database lifecycle and serialized acceptance. General booking authority, document/link authority and general workflow receipts are not included. Manual screens stay separate.

Inspected source facts:

- Both `servicerequest/application/ports.go:scopeOf` and `authorization/application/ports.go:scopeOf` collect organizations from flattened `rc.Scopes`, while PERSON restrictions already name operation permissions. Existing request `person_authority_review_test.go`, authorization `person_boundary_test.go` and identity `service_request_person_permission_test.go` contain substantive controls to preserve.
- Request reads/locks/reloads already pass named operations. `CreateInTx` and submit internals append delegated permissions for PERSON handling; request creation's `checkProviderScope` still uses its own create helper and flattened organizations. Fixing only one helper can leave borrowing or break legitimate delegation.
- Authorization/fulfilment reads intentionally admit `authorization.manage` OR `fulfilment.record` OR `service_request.read`. This genuine alternative-permission contract differs from claim review stages. Writes each require their named permission; `voucher.redeem` is not a read grant.
- `authorization.sql` derives ownership from authorization -> request and fulfilment/voucher -> authorization -> request. A fulfilment's optional provider profile is not its owner. Request ownership is `provider_tenant_organization_id` plus person. Current scoped queries combine nullable organization/person restrictions with AND.
- Request provider can change/clear in DRAFT, including after return. Person/enrollment/program are not patch fields. Supersession checks a rejected same-person/same-program request through create scope. Approved/partially approved requests cannot return/edit through current transitions; authorization's parent ownership is therefore stable under these public routes.
- All fourteen wrappers currently use raw `d.idempotent`. Request PATCH and PUT items have no wrapper. Voucher issuance deliberately cannot have one: the sole plaintext-token response must never be persisted.
- Authorization create separately has service-level key replay (`GetAuthorizationByKey`, scoped reload, `ErrKeyReplay` recovery transaction). Keys are looked up by tenant; possession of a key is not authority, regardless of the query comment describing it as the caller's own.
- Stay/booking decision workers use actorless tenant contexts without interactive grants, then invoke delegated authorization helpers. A blanket fail-closed replacement would stop approved holds. Explicit trusted system entry points are necessary; fabricated grants or empty-context bypasses are unacceptable.

These are source findings. Capture an authenticated RED reproduction before describing scoped access as a demonstrated vulnerability.

## Exact route and receipt inventory

All paths have `/api/v1` prefix. Read alternatives mean independently valid permission/scope pairs.

| Method and path | Application entry | Permission/resource | Existing receipt code |
| --- | --- | --- | --- |
| GET `/service-requests` | `List` | `service_request.read`, request, before pagination | none |
| GET `/service-requests/{requestId}` | `Get` | `service_request.read`, request | none |
| GET `/service-requests/{requestId}/versions` | `ListVersions` | `service_request.read`, parent request | none |
| GET `/service-requests/{requestId}/versions/{versionNo}` | `GetVersion` | `service_request.read`, parent request | none |
| POST `/service-requests` | `Create` -> `CreateInTx` | `service_request.create`, new resource and superseded source | `service_request.create` |
| PATCH `/service-requests/{requestId}` | `Patch` | `service_request.create`, old/new provider, same person | none |
| PUT `/service-requests/{requestId}/items` | `ReplaceItems` | `service_request.create`, request | none |
| POST `/service-requests/{requestId}/submit` | `Submit` | `service_request.submit`, request | `service_request.submit` |
| POST `/service-requests/{requestId}/return` | `Return` | `service_request.review`, request | `service_request.return` |
| POST `/service-requests/{requestId}/reject` | `Reject` | `service_request.review`, request | `service_request.reject` |
| POST `/service-requests/{requestId}/approve` | `Approve` | `service_request.review`, request | `service_request.approve` |
| POST `/service-requests/{requestId}/partially-approve` | `PartiallyApprove` | `service_request.review`, request | `service_request.partially_approve` |
| POST `/service-requests/{requestId}/cancel` | `Cancel` | `service_request.cancel`, request | `service_request.cancel` |
| GET `/authorizations` | `List` | manage OR record OR request-read, parent request | none |
| GET `/authorizations/{authorizationId}` | `Get` | same read alternatives, parent request | none |
| POST `/authorizations` | `Create` | `authorization.manage`, selected request | `authorization.create` |
| POST `/authorizations/{authorizationId}/extend` | `Extend` | `authorization.manage`, parent request | `authorization.extend` |
| POST `/authorizations/{authorizationId}/cancel` | `Cancel` | `authorization.manage`, parent request | `authorization.cancel` |
| POST `/authorizations/{authorizationId}/vouchers` | `IssueVoucher` | `authorization.manage`, parent request | intentionally none |
| GET `/fulfilments` | `ListFulfilments` | same three read alternatives, authorization's request | none |
| GET `/fulfilments/{fulfilmentId}` | `GetFulfilment` | same three read alternatives, authorization's request | none |
| POST `/fulfilments` | `RecordFulfilment` | `fulfilment.record`, selected authorization's request | `fulfilment.create` |
| POST `/fulfilments/{fulfilmentId}/complete` | `CompleteFulfilment` | `fulfilment.record`, linked request | `fulfilment.complete` |
| POST `/fulfilments/{fulfilmentId}/cancel` | `CancelFulfilment` | `fulfilment.record`, linked request | `fulfilment.cancel` |
| POST `/vouchers:redeem` | `RedeemVoucher` | `voucher.redeem`, token-resolved authorization's request | `voucher.redeem` |

`GetStatusHistory` is an application method using request-read parent authority; source search found no production route/caller. Cover it at application level without counting a twenty-sixth route. Audit actions and receipt command codes differ in places. Do not add wrappers to unwrapped routes merely for symmetry.

## Permission, PERSON and provider contract

Use `rc.Has(permission)` and valid `rc.PermissionScopes[permission]`. Missing provenance, permission presence alone, unsupported/malformed scopes, zero IDs and cross-app grants deny. TENANT requires no ID; ORGANIZATION requires a valid nonzero ID; PERSON requires a valid nonzero ID equal to trusted `rc.PersonScope()`. Never derive the bound person from payload or unaccepted scopes. A malformed grant must not veto another valid grant.

PERSON is meaningful here: a member may act on their own requests and read their authorization/fulfilment evidence when actually granted that operation. Do not copy a provider-only health/claim helper. Member app remains capped to its trusted person even with accidentally broad constructed permission maps; missing/ambiguous binding denies all. Keep review own-file refusal independently.

AppAny alternatives must remain operation-specific. PERSON read(P) cannot widen create/submit/cancel/redeem; organization read(A) cannot borrow an unrelated tenant or organization(B) grant. Valid same-operation tenant authority remains tenant-wide despite unrelated narrow scopes. For authorization reads, independently evaluate only the three declared alternatives: each PERSON branch covers its trusted person, each organization branch its provider. Do not combine permission presence from one branch with another branch's scopes or remove their constraints to create unrestricted access.

A viable local scope representation is `allowTenant`, allowed organization IDs, an optional trusted PERSON alternative, and a separate mandatory member-person cap. Query authorization is tenant RLS AND member cap AND `(allowTenant OR provider IN organizations OR person = allowedPerson)`. Fixed operations build it from one permission; reads from the declared alternatives only. No valid branch means an explicit deny scope, never nullable-unrestricted defaults. Explicit trusted system queries use a distinct construction.

Current `OrganizationIDs AND PersonID` cannot express mixed alternatives without false refusal or widening. If using the model above, change only relevant scoped queries in `servicerequest.sql` and `authorization.sql`, repository mappings and generated sqlc output. This is an internal query contract change, not a migration or public API change. Do not globally rewrite identity's `PersonRestrictionFor` or unrelated modules. Preserve its member cap. Review mixed-scope examples against identity tests before implementation; report authoritative policy conflict rather than silently changing institution rules.

Nil-provider requests: tenant authority can access them; valid PERSON authority can access the bound person's request where its type permits nil; organization-only cannot access/create/move to nil. PREAUTHORIZATION/RESERVATION provider requirements still apply. Own-person authority is not tenant-wide provider management.

Apply predicates before child/snapshot/history loads, lifecycle errors and ETag comparisons; filter lists before pagination. Keep non-disclosing foreign-ID/token errors and existing provider-assignment error classes. Patch requires create authority over both old and new resource. Supersession requires create authority over rejected source and new resource, preserving person/program lineage. Carry command authority through reload without imposing read permission.

Current request ownership controls version history under the existing contract. Provider transfer is permitted; do not add a same-provider supersession rule or rewrite snapshots. Preserve snapshot sanitization and document evidence. Cached historical responses require the separate original/current ownership check below.

## Source and child linkage

Authorization creation resolves authority from persisted `requestId`, never price quote/member-amount input. Preserve approved status/version/items, enrollment/plan mapping, unit factors and adoption evidence. Internal key replay must bind recovered authorization to expected request/source when input names it, then apply the selected authority before returning the view.

Fulfilment/voucher ownership follows the authorization's request. Optional provider profile/location/practitioner neither grant access nor redefine ownership. Preserve tenant composite FKs and item-in-authorization validation; separately record any unrelated catalog/link issue rather than silently broadening this package.

Redemption resolves token hash inside `voucher.redeem` scope before token-state errors. An inaccessible real token must be indistinguishable from unknown. Authorization/item lookup and fulfilment creation remain atomic with redemption; failure rolls back both. Source evidence is persisted tenant-scoped request/authorization/fulfilment/voucher linkage, not display names or caller-supplied identity.

## Fourteen successful receipt gates

Refresh current session/app authority after the actual idempotency lock wait, then enforce each command's exact permission and stored resource. Never use authorization-read alternatives on write replay. Preserve unsuccessful cached-outcome behavior and original successful body/status/ETag/headers with one effect. Do not rerun lifecycle/If-Match, eligibility/documents, own-file decision, approvals, reserve/consume/release, token redemption or notifications.

Use optional private request/authorization provenance in the idempotency envelope. After claim freeze, reuse suitable generic private plumbing while leaving claim-specific validation intact, or add a sibling optional field. Capture at the application point where ownership is known, independently of clinical metadata, never from public input. Fields: metadata version, command, resource kind/ID, source request ID, original person/provider, and authorization/fulfilment/voucher IDs where applicable. Distinguish trusted nil provider from absent metadata. No plaintext token or secret belongs in metadata, audit or logs. No public schema change is needed.

Request receipts bind route (or create response) ID, stored response ID, metadata request ID and immutable person. Require current command authority over both original response and current request provider/person. After A -> return/draft B transfer, neither A-only nor B-only may use one side to expose the other's receipt; A+B or the valid bound person can replay when both predicates pass. Submit/return receipts may precede transfer/resubmit. Today's header does not recover original provider.

Authorization receipts bind route/response ID, persisted authorization.request_id and metadata. Fulfilment receipts bind route/response ID, persisted fulfilment.authorization_id and authorization.request_id. Check current and recorded ownership consistently. Create gates recover the stored resource rather than trusting the submitted target. Voucher redemption returns a fulfilment: bind its chain and captured voucher identity without rerunning token validity/redemption. Existing request hashing binds the original body; never persist plaintext to improve binding.

Legacy policy:

- Successful request receipts without trusted original provider provenance fail closed unless immutable server evidence demonstrably recovers that command's exact original ownership. Do not guess from today's header, caller payload or latest snapshot. Generic fail-closed request legacy handling is acceptable.
- Authorization/fulfilment/redeem successes can recover fixed-permission authority from immutable links and the approved parent request's stable person/provider, if that lifecycle invariant is demonstrated and tested. Approved requests cannot return/edit through current transitions. Validate available response IDs and reject malformed/ambiguous shapes, missing records or contradictory metadata. Deny any legacy subtype for which the invariant cannot be proven.
- Unknown metadata versions, wrong kind/code/IDs/person/provider/source and illegal zero IDs fail closed. Never delete/rebuild receipts or invent metadata. Restoration replays exact original bytes, not recalculated totals.

Issuance stays unwrapped. Ordinary issue and booking rotation retain digest-only storage, one-live-voucher rule, window checks and revocation semantics. An Idempotency-Key supplied to issuance must not cause the token/response to be stored. Denied replay exposes no cached success and creates no business/access/workflow/ledger/outbox effect; existing IAM denial audit remains permitted.

## Delegated interactive authority and workers

Delegation uses the already checked owning operation, not a fabricated request or authorization grant. Public routes always use their own permission; no payload/header/query can opt into delegation.

For request `CreateInTx`, `SubmitInTx` and `SubmitInTxHoldingFor`, select the supplied enclosing permission set when present, rather than appending ordinary create/submit as an escape path. Health admission/extension uses `health.case.manage`. Booking confirmation already supports `accommodation.booking.create` OR `accommodation.booking.manage`; preserve independently scoped alternatives against the actual person/provider, plus the owner's booking/hold proof. Check-in and checkout delegate booking.manage only. Use the same selected authority for provider assignment, source checks and reload, not merely PERSON restriction.

Authorization `CreateDelegated`, `CreateInTx`, `ExtendValidityInTx`, `IssueVoucherInTx`, `RedeemToken` and `RecordAndCompleteInTx` must keep their declared permission sets through every lookup. Missing provenance on an interactive delegated call denies.

System workers require named trusted entry points or an explicitly constructed internal capability with no HTTP path. Never infer system trust from empty permissions, nil actor, absent app or zero-value scope. A bounded design is explicit system create/extend/issue methods taking tenant and expected request/source identity, called by health/accommodation decision gateways after existing source validation; reuse internal bodies and arithmetic. Tie request to stay/extension or booking, person/provider and approved decision; retain deterministic keys/adoption evidence. If using a capability, construct it only at that validated source boundary, not from a general `IsSystem` flag.

Interactive booking voucher reissue and actorless initial issuance currently share a gateway method. Split their call paths explicitly; `ActorID == nil` is not a system credential. Preserve atomic in-transaction stay approval/extension. Legacy health `CreateForRequest` and `ExtendValidity` adapters still exist while current decision code uses in-transaction methods; migrate their trusted contract or demonstrate no live caller and retire them through owned interfaces. Do not leave them accidentally calling newly restricted public `Get`/`Extend` without valid authority.

## Caller inventory and preservation

| Caller | Entry points/shared paths | Required contract |
| --- | --- | --- |
| Request HTTP | 13 routes; `GetStatusHistory` has no found production route | Exact own permission, member boundary, source/version checks, seven receipts. |
| Authorization HTTP | 12 authorization/fulfilment/voucher routes | Three scoped read alternatives, exact write permissions, seven receipts; issue never cached. |
| Health request gateway | `CreatePreauthorization` -> `CreateInTx`, `SubmitInTx` | `health.case.manage`, same transaction and existing case/stay/payer authority; no request grant requirement. |
| Accommodation request gateway | `CreateReservation` -> `CreateInTx`, `SubmitInTxHoldingFor` | Booking create/manage alternatives, own-person/provider, held entitlement and frozen conversion proof; no second reserve. |
| Stay decision worker | `HandleServiceRequestDecided` -> gateway `CreateForRequestInTx`, `ExtendValidityInTx` | Actorless tenant/source contract; atomically create extension hold, extend original validity and update stay; redelivery/no-op preserved. |
| Booking decision worker | `HandleServiceRequestDecided` -> gateway `CreateForRequest` -> `CreateDelegated`, then `IssueVoucherInTx`; orphan cleanup | Explicit source contract; adoption of existing reservation; initial plaintext discarded; PC06 handoff/race/orphan proofs retained. |
| Booking voucher reissue | `IssueBookingVoucher` -> gateway `IssueVoucher` -> `IssueVoucherInTx` | Interactive create/manage alternatives, actual source, rotation returns token once; no worker privilege path. |
| Booking check-in/out | `gateway/after.go:RedeemVoucherToken` -> `RedeemToken`; `RecordStayFulfilment` -> `AuthorizationLines`, `RecordAndCompleteInTx` | Booking manage, actual authorization, expected-token/authorization match, outer transaction. |
| Booking cancellation/no-show/cleanup | `RevokeVouchersInTx`, `ReleaseUnused`, `Consume`, `AuthorizationLines`, `BookingCancellationEvidence`, `SettleBookingPenalty`, `RetireBookingOrphanInTx` | Existing explicit tenant/source/transaction contract, terminal booking/hold evidence and conservation; no synthetic grants. |
| Health discharge/cancel | gateway `ReleaseUnused` | Tenant/actor/authorization from authorized stay; current hold arithmetic in outer transaction. |
| Claim submit/review/correction | gateway `Consume`, `ConsumeAllocations`, `ReleaseUnused`, `UndoConsumption` | Completed lineage checks, explicit tenant/actor/authorization/service quantities and stable keys; preserve completed claim package. |
| Scheduler | `platform/scheduler/authorization.go` -> `ExpireAuthorizations` | Enumerated tenant system job, repeatable expiry/release; no interactive grant requirement. |
| Authorization internals | load/reload, by-key discovery/recovery, shared issue/redeem/fulfilment bodies | Explicit scope; key lookup never grants disclosure; children only after parent authority. |
| Controlled seed/fixtures | Direct application entry points | Attach only requested permission provenance or documented trusted fixture contract; no runtime fallback and no durable seed. |

`cmd/worker/main.go` registers both request-decided subscribers. Consumption/allocation/undo/release, expiry and booking evidence methods intentionally use explicit tenant/source contracts; do not replace them with interactive checks. Repeat whole-repository caller searches before freeze, accounting for all `scopeOf`, `delegatedScope`, `Scope{}`, constructed contexts and exported internal methods. A method's name alone does not establish trust.

## Authenticated acceptance

Use root's disposable native instance, real session/app/grants, providers A/B, persons P/Q, two tenants, valid request/authorization/fulfilment states, nil-provider eligible requests and private voucher fixtures. Serialize database execution; do not mutate the retained demo or print tokens.

1. Capture an authenticated RED scope-borrowing reproduction with valid input/lifecycle/ETag and a sentinel. Record exact operation and unchanged-effect evidence, distinguishing source suspicion from reproduction.
2. Exercise all eight reads and seventeen writes, including unwrapped PATCH/items/issue. Cover foreign parent/child/version/source IDs, list filters and keyset boundaries, omitted/cleared/reassigned provider, supersession, own-person/cross-person and each authorization read alternative.
3. Prove read alternatives do not form an unrestricted cross-product: PERSON(P) request-read plus manage(A) covers only valid P/A alternatives, never B/person Q. Redeem(B) cannot expand read(A); request-read(B) cannot expand manage/record/redeem(A). Include same-permission tenant positive with unrelated narrow grants, valid+malformed, missing provenance, unsupported/zero scopes, wrong PERSON binding, missing member binding, cross-app and cross-tenant.
4. Member app stays bound despite constructed broad maps. AppAny uses same-operation grants only. Own-person create/submit/cancel and authorization reads stay positive without provider management; own-file review still refuses. Delegated health/booking works with only owning authority and cannot borrow ordinary request/authorization scope; public routes cannot select delegation.
5. For all fourteen codes, create a successful receipt, revoke/reassign only original operation authority while retaining unrelated access, deny with no stored success/effects, restore and require original bytes/status/ETag and one effect. Include a real lock wait during authority change, session/app revocation, request A -> return/draft B transfer, malformed metadata/link/route/body and every legacy branch.
6. Authorization create needs HTTP replay and application by-key/unique-conflict controls: same-source positive, inaccessible stored source, different request under an existing key, and no duplicate reserve. Caller input/key possession cannot authorize the recovered source.
7. Voucher controls: foreign real token indistinguishable from unknown before state errors; item mismatch rolls back; no plaintext in stored receipts/audit/log/database payloads; replay creates no second fulfilment; duplicate redemption retains existing refusal; issue stays uncached and rotation revokes old digest.
8. Denials leave request versions/items/status events, authorization/fulfilment/voucher rows/counters, ledger/reservations, eligibility/rule evaluations, outbox, notification/workflow and business audit unchanged. IAM denial audit is allowed. Successful cases assert exact arithmetic and conservation, not HTTP codes alone.
9. Preserve request documents/snapshots, person/tenant tests, authorization person/in-transaction/unit-factor/allocation tests, health person-wrapper/atomic stay decisions, booking/PC06 handoff/orphan/reissue/check-in/out/cancellation/no-show and claim lineage/consumption/correction regressions. Explicitly prove actorless worker redelivery, approval/expiry/cancel races and repeated scheduler expiry without fabricated grants.

## Ownership, mocks and validation

| Owner | Exclusive write scope |
| --- | --- |
| Native Sol implementer | Request/authorization application and repositories; scoped SQL plus generated sqlc output; HTTP receipt seams; `cmd/api/main.go` and new gates; minimal private metadata plumbing coordinated with completed claim code; uniquely named native tests. |
| Integration Sol implementer, only if useful independent work | Health/accommodation ports/gateways/decision call sites for explicit delegation/system contracts and unique caller tests; agree interfaces with native owner first. Root may own this instead. |
| Root or mock Sol | `servicerequest-handlers.ts`, `authorization-handlers.ts`, dedicated authority tests and minimal caller mock adaptations; preserve shared exports. |
| Independent Sol reviewer | Read runtime/SQL/delegation changes; independent authenticated `cmd/api/request_authorization_authority_review_test.go` or agreed splits; notes. Runtime fixes go to owning implementer. |
| Root | Integration, service/database scheduling, freeze, final suite and report/HANDOVER/roadmap. |
| Astra | This plan only. |

Mocks need operation-specific person/provider predicates, true scoped read alternatives and matching nil-provider/transfer behavior. Do not globally change organization helpers for unrelated modules. Native tests own durable receipts, locks, worker handoff and ledger transactions; report mock gaps explicitly.

After freeze run affected request/authorization application/HTTP and repository suites, sqlc generation checks when queries change, platform idempotency, `cmd/api`, changed health/accommodation application/gateways, worker/scheduler compilation and claim integration regressions. Retain prior clinical/case/report/stay/claim receipt tests because shared wiring may change. Run focused request/authorization mocks and booking/inpatient callers, API-client typecheck, scoped formatting/lint, Go formatting/vet/pinned lint and API build. Verify no migration/OpenAPI input change; do not claim public schema regeneration was required for internal SQL edits.

Close only after independent green review and a bounded report separating source findings, authenticated reproduction, route/receipt coverage, worker preservation and mock limits. This does not complete WP-I10-04 or authorize the next unrelated candidate automatically.

## Bounded correction addendum: pending booking request withdrawal

Date: 2026-10-15. Planning: Astra. Status: PLANNED CORRECTION within this request/delegation package; no runtime change made by this addendum. Root's combined acceptance/source freeze remains in force until root schedules the correction. This is a discovered required caller regression, not a general booking-authority expansion. Document work is paused.

### Actual gap and preserved contract

`accommodation/application/cancellation.go:CancelBooking` calls `withdrawPendingRequest` before opening its final booking transaction. The helper reads the booking, checks cancellability, then forwards only ServiceRequestID for a PENDING_APPROVAL booking. `accommodation/infrastructure/gateway/after.go:CancelReservation` calls public request `Get` for a row version and then public `Cancel`. It treats Get's ErrRequestNotFound as success and tolerates a request already decided/cancelled. With the newly exact public permissions, an authorized booking desk without service_request.read receives the non-disclosing not-found; it can then cancel the booking while silently leaving its request pending.

This is a real role combination: PROVIDER_RESERVATION has accommodation.booking.manage and no service_request.read/cancel. The existing booking HTTP `requireBookingWrite` accepts accommodation.booking.create **or** accommodation.booking.manage, for member and desk respectively. Requiring or granting request.read/cancel would alter the established role contract. A source search found no equivalent health CancelReservation/CancelFor adapter; do not introduce one speculatively.

### Minimal correction contract

Add a named application entry such as `servicerequest.Service.CancelForBooking` and route only this internal booking gateway to it. Carry booking ID as well as expected request ID across RequestPort (a small typed source input is suitable). Update withdrawPendingRequest, gateway, NoRequests and affected test doubles together. Prefer an error-only return: the booking needs withdrawal, not a projected request view or public read grant. Reuse the internal cancellation mutation and event/audit behavior without broadening public `Cancel` or adding a generic freely supplied permission list.

The entry owns a tenant transaction and proves the source from persisted rows before mutation or terminal-state no-op. Load/join booking, property and exact linked request, checking all of:

- Nonzero tenant, booking and expected request identities; persisted booking.service_request_id equals the target request. A caller-supplied request ID, matching provider alone or shared person alone is insufficient.
- Persisted request is the RESERVATION source for this booking; booking/request person and provider agree, and booking.property_id resolves to the persisted property's provider. Apply any already-established additional immutable source linkage, without inventing new eligibility or financial policy.
- Current actor has independently valid app-filtered accommodation.booking.create **or** accommodation.booking.manage authority for that exact person/provider, with the existing mandatory member-person cap. Tenant/org/PERSON handling follows the package's established delegated scope model. No borrowing service_request.read/cancel scopes, unrelated organizations, other-app grants or SelfPersonID; no nil-actor or empty-permission system bypass.
- Use persisted source evidence in the same cancellation transaction, rechecking it against the locked request rather than trusting the earlier booking read. Do not accept input person/provider/property as evidence; if carried for consistency, compare it to persisted data.

The existing public request Cancel route, its service_request.cancel-only scope, optimistic If-Match semantics and successful receipt gate stay unchanged. The new entry has no HTTP selector, permission-grant fabrication or new receipt code. Confirm public Get/Cancel still deny booking-only contexts while delegated withdrawal succeeds.

### State, races and retry behavior

Remove the gateway's blanket swallowing of request-not-found for this delegated call. Missing/mismatched/foreign sources and failed authority must return a non-disclosing failure and stop booking cancellation before its effects. Tolerated outcomes are only those established **after** exact source and authority proof: a request already cancelled or decided may be a no-op so an authorized user can still cancel the booking. A lifecycle error must never hide failed provenance.

Inside the request transaction, lock the proven request and inspect its current state/version. For a still-cancellable request, use that locked version and the existing item/status/event/audit mutation; no stale public Get is necessary. Preserve the existing distinction between pending withdrawal and decided-request booking cancellation. Do not re-evaluate eligibility, consume/release entitlement or cancel an authorization inside this helper.

Keep the existing two-transaction choreography: withdrawal commits before the final booking cancellation transaction. Do not hold booking rows or a pooled transaction across another service transaction. Review existing booking-decision/request lock order before adding any source-row lock; stabilize any mutable source fields in that same request transaction with consistent lock ordering or demonstrate their relevant immutability. Recheck final booking status through its existing locked cancellation path. If approval wins the request lock, withdrawal becomes a proven decided no-op and existing approval/cancellation handoff/orphan logic applies. If withdrawal wins, the reviewer cannot approve the cancelled request. Preserve existing decision-event redelivery behavior.

If request withdrawal commits but booking cancellation later fails, a retry must recognize the same proven cancelled source without a second request transition/event and can continue the existing booking cancellation path. Repeated booking cancellation keeps the current transition/receipt semantics and one inventory/ledger effect; this addendum does not promise a new cross-module atomic transaction. Already confirmed booking cancellation continues through its existing path without requiring an unnecessary request withdrawal.

### Required focused evidence and ownership

Native Sol owns the request method/internal cancellation reuse, source query/repository mapping and minimal accommodation port/gateway/caller correction, coordinating file ownership with root. No production edits begin until root releases the current acceptance freeze. Independent Sol verifies the new proof and negatives. Astra changes this plan only; no new policy approval is required for restoring the established delegation contract.

Capture the pre-fix pending-booking failure with an actual resolved PROVIDER_RESERVATION role; assert both booking and linked request states, not just HTTP success. Then prove:

1. Provider booking.manage-only and own-member booking.create-only contexts, with **no** request.read/cancel, can withdraw their exact pending request and cancel their booking. Member fixture deliberately removes request grants; trusted PERSON binding remains. Actual role-resolution test proves the real desk combination.
2. Public request Get and Cancel remain refused for those same booking-only contexts. A second same-provider/same-person request or booking cannot be substituted. Reject foreign tenant, wrong request/booking/property/provider/person, missing persisted source and malformed scope without request, booking, item, event, inventory, ledger or outbox mutation.
3. Booking manage(A) plus unrelated request/read/cancel(B), or unrelated booking scope, cannot withdraw B. A valid own-member branch cannot withdraw another person's source even with broad constructed maps. Both legitimate booking alternatives are evaluated as independent scope pairs.
4. Already cancelled and decided same-source requests are authorized no-ops; unknown/foreign is not. Exercise approve-versus-withdraw locking, duplicate/concurrent cancellation and retry after withdrawal commit with later booking failure. Assert one request cancellation event and conserved existing booking inventory/ledger effects. Reuse existing handoff/orphan race tests rather than redesigning them.
5. After the initial combined suite finishes and the correction is final, rerun full request application and HTTP suites (the shared Cancel body changes), focused repository/gateway checks, new booking delegation proofs, all affected booking cancellation/handoff race tests including the existing partial-hold pending case, and authenticated request receipt regressions. Compile all maintained Go packages, including workers. Retain initial final authorization arithmetic/health/claim/identity results only where source/dependency hashes remain unchanged. Use source-dependency evidence to exclude unrelated price/room/catalog booking tests from an unnecessary blanket rerun; if the correction touches their dependencies materially, expand the selection. Root reports this as composed acceptance, with exact commands/test selection, source manifests and pre-/post-correction outcomes, never a single all-green full run. No health equivalent, public route/receipt count, migration, role grant or API contract change is added.

## Local completion record — 2026-10-15

The composed final receipt records 597 unique top-level passes / 1,024 including subtests, zero skips, failures or source drift. It combines the initial 572-pass/19-failure run with focused reruns: six new booking tests, 57 request application/request HTTP/authorization HTTP tests, 37 affected booking tests, one health fixture correction and seven authenticated receipt tests. The initial run remains a recorded failure; this is not a single full-green run. The booking-only pending-withdrawal gap was corrected and independently reviewed; all six new real-DB tests pass, including the resolved `PROVIDER_RESERVATION` role and both forced request-lock orders. Static checks pass across 359 Go files; the maintained compile, API build, vet, pinned lint and diff check pass. The 194-file contract inventory has 190 unchanged and four planned internal SQL changes; repeat sqlc generation has 62 files with no drift. The four mocks and 62 generated artifacts are hash-stable. See `tmp/i10-04-request-authorization-authority/final-acceptance-receipt.json` and the linked completion report. App-only reload and test-database cleanup also completed; their receipts are documented in the report.

