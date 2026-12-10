# I10-04 ordinary document and link authority report

Date: 2026-10-16. Planning owner: Astra. Implementation/review: separate Sol agents. Mock parity: Sol. Documentation: Luna. Integration owner: root.
Status: **COMPLETE LOCALLY** for the bounded document/link authority slice, including verification and shared lifecycle closeout. Acceptance is composed from overlapping base coverage and corrected document/authenticated suites; it is not one all-packages final-source run. The member, generic target and external integration limits below remain open.

## Scope delivered

The slice covers operation-specific permission provenance for the seven ordinary `/api/v1/documents` routes below, the three existing successful command receipts, the narrow booking-evidence alternative, and the trusted rendered-export storage caller needed to preserve exports.

| Method/path (prefix `/api/v1`) | Operation authority | Receipt |
|---|---|---|
| GET `/documents` | `document.read` | none |
| GET `/documents/{documentId}` | `document.read` | none |
| POST `/documents` | `document.upload` | `document.upload_create` |
| POST `/documents/{documentId}/complete` | `document.upload` | `document.upload_complete` |
| POST `/documents/{documentId}/download` | `document.read`, plus existing linked/export restrictions | none |
| POST `/documents/{documentId}/links` | `document.link` OR the narrowly eligible `document.booking_evidence.link` branch | `document.link_create` |
| DELETE `/documents/{documentId}/links/{linkId}` | `document.link` only | none |

`ScanHistory` has a read predicate but is not an eighth route. Legal-hold operations and their `legal_hold.place` / `legal_hold.release` receipts remain outside this slice and keep their separate authority behavior.

For staff operations, each selected permission is checked against its own valid, app-filtered scope provenance. A valid organization grant includes its organization's documents and tenant-owned documents under the established policy; a valid tenant grant remains tenant-wide. Missing, malformed, unsupported or unrelated provenance cannot widen the selected operation. Upload checks apply to the actual returned object after a digest hit, including its stored owner. Link creation carries its selected ordinary or booking-evidence branch through authorization and receipt handling; deletion does not inherit the booking alternative. Existing booking source/target checks remain in place and use persisted booking/provider data.

The three native receipt gates recheck current authority after waiting for the PostgreSQL idempotency lock. Successful replay preserves the stored response, including its URL and expiry, status and headers, and does not repeat the underlying upload, completion, scan or link side effects. Cache-Control behavior is preserved. Receipt checks bind the route and persisted object/link evidence; cases where a deleted link cannot be proven from current rows use trusted private receipt provenance or fail closed. Download remains outside idempotency.

The rendered-export store path uses a process-local `RenderedExportSource` capability with private `tenantID`, `exportID`, `documentID` and `kind` fields, returned only by the specific `StoreRenderedExport` operation after the rendered document is stored. `LinkRenderedExport` rejects zero or missing capability fields, then verifies the persisted export tenant, kind, eligible status and unassigned document, matching logical ownership, and the CLEAN rendered-document verdict before creating the fixed `EXPORT` aggregate and document-type link with `report.export` required. The capability binds the newly stored document to its source export and cannot be assembled by general callers. An empty actor/permission context no longer supplies authority to public `LinkDocument`. Export download continues to derive authority from the authoritative report-export row and its provider, kind, expiry and TTL restrictions, rather than treating an editable ordinary link as authority. This seam does not add a general target-authority resolver.

The existing member behavior is narrowly isolated to the resolved member application with its trusted unique PERSON binding and selected permission. It remains a compatibility path only: member document ownership is unresolved and is **not hardened, proven, or certified** here. Generic link-target authority, scoped `RequiredPermission` enforcement, and clinical target/purpose/sensitivity policy also remain outside the slice. Billing's independent link-writing path is not covered by changes to the document application.

## Authenticated evidence

The independent authenticated RED review reproduced two pre-change failures through the production API router, real session cookies/CSRF, persisted grants, PostgreSQL document tables and an in-memory object store: a provider with read scope A and unrelated upload scope B read a B-owned document, and revoked grants still replayed successful create, complete and link receipts. The initial fixture-selection error was corrected and is not counted as an authority failure.

Root reran the corrected independent authenticated suite using disposable PostgreSQL at `127.0.0.1:56432`, the production router, real session cookies/CSRF, persisted app-filtered grants and PostgreSQL receipt locks, with an in-memory recording object store. It passed **8 top-level tests and 2 named lock-wait subtests**. The final eight-test transcript is `tmp/i10-04-document-link-authority/tests-document-api-correction.jsonl`. The earlier seven-test independent review and its summary are retained in `authenticated-review-final.log` and `authenticated-green-review.md`; they precede the duplicate-grant correction. The reviewed cases covered all seven routes; independent operation scopes; valid organization access to tenant-owned rows and explicit denial after grant expiry; no denied upload row/storage probe/signed download; completion without read; booking alternative selection and receipt replay after booking progression; rejection of arbitrary-link and delete use of the narrow permission; isolated linkless pending member compatibility; exact successful receipt bytes/status/URL expiry/cache headers; permission revocation/restoration and lock-wait revocation; cross-app and other-tenant same-receipt denial; actual session revocation during lock wait returning 401, followed by restoration and exact response replay; duplicate same-organization grants deduplicating while preserving A+B scope alternatives; malformed receipt proof; legacy upload recovery and fail-closed legacy link receipt; deleted-link replay without reinsertion; and digest-hit authorization against the returned object's actual owner.

This review used no external object store or scanner. It does not alone establish all export preservation or external integration behavior. The actual ClamAV EICAR integration case was explicitly skipped; no external integration pass is claimed.

## Mock parity

The mock implements the operation-specific read, upload, ordinary link and booking-evidence link checks on the ordinary document handlers, including the isolated member compatibility branch. Its seed convention maps missing or empty fixture scopes to explicit TENANT; that convention is not runtime provenance evidence. Legal-hold handlers retain separate legacy scope behavior.

The focused mock verification passed: 8 files, 200 tests; API-client typecheck; ESLint with zero warnings; Prettier check; and `git diff --check` on the five changed files. The mock handlers had no document receipt replay model before this change, so **no mock receipt gate or receipt replay certification is claimed**. Native receipt gates are the authority implementation.

## Verification and lifecycle

| Check | Current evidence |
|---|---|
| Authenticated RED | Two pre-change authority defects reproduced; fixture setup error excluded. |
| Authenticated GREEN | Corrected final review: 8 top-level tests / 10 including subtests; includes cross-app/other-tenant receipt denial, lock-wait session revocation and duplicate-scope deduplication. |
| Mock parity | 8 files / 200 tests passed; typecheck, ESLint, Prettier and scoped diff check passed. |
| Native static checks | Final root receipt at 21:43:17Z: 182 Go files formatted; vet, pinned lint and build passed; 194 contracts checked (192 unchanged, 2 expected document query/generated changes); no public schema or migration change; sqlc 62/62 with no drift. Maintained Go compile roots (`api`, `cmd`, `db`, `internal`, `tests`) passed. |
| Native composed acceptance | `acceptance-composed.json`: **246 unique top-level / 430 including subtests, zero failures, one explicit live-ClamAV EICAR skip**. It composes base core 231/366, booking 2/33, reimbursement 11/29, corrected document suites 32/36 (one skip), and corrected authenticated suite 8/10. Component runs overlap; do not add them as unique totals. This is not a single all-packages final-source run. |
| Source stability | 297 final Go sources with stable inventory. Between base and correction, only `internal/document/application/ports.go`, `internal/document/application/operation_scope_test.go`, and `cmd/api/document_authority_review_test.go` changed. The corrected authenticated review includes the duplicate-role RED then GREEN and confirms scope deduplication preserves distinct A+B organizations. |
| External ClamAV/object-store integration | EICAR integration explicitly skipped; no external integration pass. |
| Shared service lifecycle and cleanup | App-only reload at 21:45:52.890Z: API/Admin/Provider/Member healthy, owned listeners verified, native processes unchanged, no seed/migration; entry `http://127.0.0.1:5181/`. Cleanup at 21:46:28.943Z stopped only owned private PostgreSQL 56432 after confirming zero clients and zero leftover test databases; API 8090 and Admin 5181 returned HTTP 200, durable PostgreSQL 5432 remained alive. |

Native review evidence is under `tmp/i10-04-document-link-authority/`, including `authenticated-red-review.md`, `authenticated-green-review.md`, `authenticated-review-final.log`, `acceptance-composed.json`, and root static receipts. Mock details and changed-file hashes are in `mock-parity-report.md`.

No browser/manual UI walkthrough, durable seed, migration, deployment or commit is included in this report. At closeout, the next legal-hold slice was [completed locally](I10-04-legal-hold-authority-report.md); its bounded acceptance and remaining limits are recorded there. WP-I10-04 remains ACTIVE, and member ownership/scoped-target limitations remain open.
