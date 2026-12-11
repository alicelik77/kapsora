# I10-04 legal-hold authority report

Date: 2026-10-16. Planning owner: Astra. Native implementation and independent review: Sol. Mock parity: Sol. Documentation: Luna. Integration owner: root.
Status: **COMPLETE LOCALLY** for the bounded two-route/two-receipt legal-hold authority slice, including final-source verification and shared service lifecycle closeout. WP-I10-04 remains ACTIVE; the explicit target and lifecycle limits below remain open.

## Scope delivered

The bounded slice covers the two existing legal-hold commands and their successful idempotency receipts:

| Method/path (prefix `/api/v1`) | Operation authority | Receipt |
|---|---|---|
| POST `/legal-holds` | `document.legal_hold.manage` | `legal_hold.place` |
| POST `/legal-holds/{legalHoldId}/release` | `document.legal_hold.manage` | `legal_hold.release` |

Both commands require dedicated legal-hold operation provenance in the resolved staff app. Scope is taken from `document.legal_hold.manage`; document read, upload and link grants are not borrowed. Standard backoffice TENANT_ADMIN remains able to manage existing tenant object, person, aggregate and multi-target holds without `document.read` or clinical permissions. The package adds no permission, standard-role grant or app permission change. Mock fixture normalization supplies explicit TENANT scopes to exactly three existing admin memberships (`admin.a` DEMO_A, `admin.b` DEMO_B and `both.ab` DEMO_A); their permissions, tenant assignments and app resolution are unchanged.

For an object-bearing place, authority is checked against the stored object's owner before insertion or duplicate-active-target disclosure. Release first loads the tenant-scoped hold and checks its stored object target before exposing release state, version or reason. A hidden release target returns the non-disclosing hold-not-found result. Receipt checks use the same legal-hold permission scope and stored target facts. Hold reasons remain part of an authorized hold response but are not copied into audit details or evidence logs.

## Receipt behavior

The production gates cover both `legal_hold.place` and `legal_hold.release`. After a real PostgreSQL idempotency lock wait, the gate uses refreshed session, membership, grants and app context before returning a successful cached response. It binds the route and original response to the same-tenant persisted hold and its retained targets, then reapplies current operation and object authority. A placement receipt remains a receipt of the original placement after a later legitimate release; a release receipt does not repeat the original active/version transition or overwrite release fields. Neither receipt requires CLEAN bytes, current storage existence or a fresh signed URL.

Retained target rows are used as receipt evidence because public place/release commands do not change those targets. This package does not delete or rebuild existing receipts. Root's serialized final-source campaign passed **146 unique top-level tests / 234 including subtests, zero failures, and one explicit `TestEicarAgainstLiveClamAV` skip**. The three serial runs on the same final source passed core 122/158, API 22/43 and booking 2/33. The independent authenticated review overlaps the API run and is not added to these totals. All 304 Go source hashes and inventory had zero drift. Acceptance receipts `tmp/i10-04-legal-hold-authority/acceptance-summary.json` and `receipt.json` were verified at `2026-10-15T22:19:08.3758267Z`.

## Authenticated evidence

The independent authenticated RED review reproduced four pre-change authority failures through the production API router and persisted authorization/receipt state: unrelated permission scope widened object place and release, and revoked grants still replayed successful place and release receipts. Later authenticated GREEN work exercised standard tenant-admin target preservation, response/receipt binding, revoked sessions and grants after lock waits for both receipt codes, scope alternatives, and hidden released holds.

The independent GREEN transcript passed **5 top-level tests and 16 subtests (21 including subtests), with no skips**. It includes audit permission-label and reason-absence assertions, plus legacy receipt assertions that require no private metadata. The reviewed test source SHA-256 is `05AF7EBD89915CCD6DD9741E12B0C2815628A8CF819A5C00C5CE3D2709FB1C87`; see `tmp/i10-04-legal-hold-authority/authenticated-green-final.txt` and `tmp/i10-04-legal-hold-authority/authenticated-review-report.md`. The reviewer did not test sponsor HR or PROVIDER_RESERVATION roles, a separately seeded foreign-tenant object, malformed tenant-scope grant shapes, unknown private-metadata versions, every possible response-target mutation, or direct storage-call counters. Database constraints reject malformed tenant-scope grants. The review also does not prove organization-scoped person/aggregate ownership or person-hold retention, aggregate-link deletion safety, canonical-byte lifecycle, or hold/purge concurrency. The exact release-time binding compares UTC microsecond-truncated timestamps, matching pgx timestamptz encoding.

The native implementation changes no public schema, migration, query contract or response envelope. The unused legacy `legacyScopeOf` helper was removed. Root's final static receipt records 189 Go files formatted; vet, pinned lint, build and diff check passed; all 194 contract files are unchanged, with no query, schema or envelope delta. A post-reload source check at `2026-10-15T22:20:44.5227082Z` confirmed 304 Go files, 194 contracts and all five owned mock files unchanged from acceptance (`tmp/i10-04-legal-hold-authority/final-source-check.json`).

## Mock parity

The maintained mock handlers enforce app-filtered `document.legal_hold.manage` provenance and stored-object scope for both commands. The organization-scoped person/aggregate-only behavior remains tenant-local legacy behavior, and an object in a multi-target command does not prove authority over its person or aggregate targets. The mock does not model durable receipt replay or PostgreSQL lock-wait semantics.

The focused mock run passed **55 tests in 3 files**, and the full mock suite passed **442 tests in 34 files**, with zero failures or skips. API-client typecheck, ESLint with zero warnings and Prettier check passed. These are mock results, not native receipt evidence.

## Explicit limits

Organization-scoped person and aggregate target ownership remains unresolved. The compatibility behavior is tenant-local and does not establish ownership. The package also makes no claim about person-hold retention coverage, aggregate-link deletion, canonical/shared-byte protection, or hold-versus-purge concurrency. It does not add a universal aggregate registry or infer person authority from document links.

No external scanner or object-store integration, manual screen walkthrough, deployment, durable seed, migration or commit is claimed. Broader member ownership, clinical target policy and other boundaries remain open as recorded in the plan.

## Verification and lifecycle

| Check | Current evidence |
|---|---|
| Authenticated RED | Four pre-change failures reproduced; see `tmp/i10-04-legal-hold-authority/authenticated-red.txt`. |
| Authenticated GREEN | Final independent review: 5 top-level / 16 subtests (21 including subtests), zero skips; includes audit/reason and legacy receipt assertions. Its uncovered scenarios are listed above and in `tmp/i10-04-legal-hold-authority/authenticated-review-report.md`. |
| Mock parity | Focused 3 files / 55 tests and full 34 files / 442 tests passed; typecheck, ESLint and Prettier passed. See `tmp/i10-04-legal-hold-authority/mock-parity-report.md`. |
| Native root acceptance | Final-source campaign: 146 unique top-level / 234 including subtests, zero failures and one explicit live-ClamAV EICAR skip. It comprises three serial runs on the same final source (core 122/158, API 22/43, booking 2/33); the independent authenticated review overlaps API and is not additive. 304 Go source hashes/inventory had zero drift. |
| Native static checks / source stability | Final receipt: 189 Go files formatted; vet, pinned lint, build and diff check passed; 194 contracts unchanged, no query/schema/envelope delta. |
| Service lifecycle / cleanup | App-only reload at `2026-10-15T22:20:05.0449498Z`: API/Admin/Provider/Member healthy, owned listeners verified, native processes unchanged, no seed/migration; entry `http://127.0.0.1:5181/`. Cleanup at `2026-10-15T22:20:19.0869940Z` stopped only owned test PostgreSQL 56432 after confirming zero clients and zero test databases; no listener remained, API 8090/Admin 5181 returned HTTP 200, and durable PostgreSQL 5432 remained alive. See `tmp/i10-04-legal-hold-authority/reload.json` and `cleanup.json`. |

The next package is the [health access-log authority plan](I10-04-health-access-log-authority-plan.md), PLANNED ONLY and owned by Astra. The intervening [report-type filter authority package](I10-04-report-type-filter-authority-report.md) is COMPLETE LOCALLY. WP-I10-04 remains ACTIVE. This package does not close organization-scoped person/aggregate ownership, person-hold retention, aggregate-link deletion, canonical-byte lifecycle, hold/purge concurrency or broader security review.
