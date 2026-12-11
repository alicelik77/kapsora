-- Document object, version, link, scan result and legal hold queries (WP-I4-04,
-- v1.2 9.15, 19.x, 39.14).
--
-- Four properties shape this file.
--
-- **No statement here reads or writes a file body.** There is none to read: the object
-- store holds the bytes and these rows hold the key they are under. The only bytea that
-- appears at all is a 32-byte digest.
--
-- The boundary pairs explicit denial with either a member's bound person or staff's
-- tenant/organization alternatives. Denial wins first. A person scope requires the
-- logical object's owner_person_id; it never inherits the tenant-owned allowance.
-- Staff with NULL scope_ids retain tenant-wide authority, while organization ids
-- include their organizations and tenant-owned rows. These predicates run before
-- paging and in every single-object read, so inaccessible objects answer not found.
--
-- The scan status is never a parameter. PENDING is the insert default, MarkScanning moves
-- to SCANNING, and CLEAN, INFECTED and FAILED each have a statement of their own whose
-- predicate carries the status it may move from. There is deliberately no way for a caller
-- to hand this file a status.
--
-- PromoteDocumentObject is the only statement that writes bucket = 'secure', and its
-- predicate carries the CLEAN verdict that earns it.

-- name: CreateDocumentObject :one
-- The id and the key are given rather than generated: the key contains the id, so they are
-- one decision made in one place. created_at and uploaded_at are the service clock's moment
-- when one is passed, the same clock the object key's date comes from.
INSERT INTO document.object (
    id, tenant_id, object_key, classification, original_filename, content_type,
    owner_tenant_organization_id, owner_person_id, uploaded_by, created_by, updated_by,
    created_at, updated_at, uploaded_at)
VALUES (sqlc.arg('id'), sqlc.arg('tenant_id'), sqlc.arg('object_key'),
        sqlc.arg('classification'), sqlc.arg('original_filename'), sqlc.arg('content_type'),
        sqlc.narg('owner_tenant_organization_id'), sqlc.narg('owner_person_id'), sqlc.narg('actor_id'),
        sqlc.narg('actor_id'), sqlc.narg('actor_id'),
        COALESCE(sqlc.narg('created_at')::timestamptz, clock_timestamp()),
        COALESCE(sqlc.narg('created_at')::timestamptz, clock_timestamp()),
        COALESCE(sqlc.narg('created_at')::timestamptz, clock_timestamp()))
RETURNING id, object_key, bucket, classification, original_filename, content_type,
          byte_size, sha256, scan_status, owner_tenant_organization_id, owner_person_id,
          duplicate_of_object_id, uploaded_by, uploaded_at, purged_at, created_at, row_version;

-- name: GetDocumentObject :one
SELECT o.id, o.object_key, o.bucket, o.classification, o.original_filename, o.content_type,
       o.byte_size, o.sha256, o.scan_status, o.owner_tenant_organization_id, o.owner_person_id,
       o.duplicate_of_object_id, o.uploaded_by, o.uploaded_at, o.purged_at, o.created_at,
       o.row_version
  FROM document.object o
 WHERE o.tenant_id = sqlc.arg('tenant_id')
   AND o.id = sqlc.arg('id')
   AND NOT sqlc.arg('scope_denied')::bool
   AND ((sqlc.arg('scope_person')::bool AND o.owner_person_id = sqlc.narg('scope_person_id')::uuid)
        OR (NOT sqlc.arg('scope_person')::bool AND
            (sqlc.narg('scope_ids')::uuid[] IS NULL
             OR o.owner_tenant_organization_id IS NULL
             OR o.owner_tenant_organization_id = ANY(sqlc.narg('scope_ids')::uuid[]))));

-- name: LockDocumentObject :one
-- The worker's read. It carries no scope: the worker acts for the system rather than for a
-- person, and a scan skipped because nobody happened to hold the document's organization
-- would leave a file unscanned.
SELECT o.id, o.object_key, o.bucket, o.classification, o.original_filename, o.content_type,
       o.byte_size, o.sha256, o.scan_status, o.owner_tenant_organization_id, o.owner_person_id,
       o.duplicate_of_object_id, o.uploaded_by, o.uploaded_at, o.purged_at, o.created_at,
       o.row_version
  FROM document.object o
 WHERE o.tenant_id = sqlc.arg('tenant_id')
   AND o.id = sqlc.arg('id')
   FOR UPDATE;

-- name: ListDocumentObjects :many
-- Keyset pagination on (created_at DESC, id DESC); the caller asks for limit+1 rows to
-- learn whether a next page exists. Filtering by a record is an EXISTS over the links,
-- because a document may belong to several records and a join would return it once per one.
SELECT o.id, o.object_key, o.bucket, o.classification, o.original_filename, o.content_type,
       o.byte_size, o.sha256, o.scan_status, o.owner_tenant_organization_id, o.owner_person_id,
       o.duplicate_of_object_id, o.uploaded_by, o.uploaded_at, o.purged_at, o.created_at,
       o.row_version
  FROM document.object o
 WHERE o.tenant_id = sqlc.arg('tenant_id')
   AND NOT sqlc.arg('scope_denied')::bool
   AND ((sqlc.arg('scope_person')::bool AND o.owner_person_id = sqlc.narg('scope_person_id')::uuid)
        OR (NOT sqlc.arg('scope_person')::bool AND
            (sqlc.narg('scope_ids')::uuid[] IS NULL
             OR o.owner_tenant_organization_id IS NULL
             OR o.owner_tenant_organization_id = ANY(sqlc.narg('scope_ids')::uuid[]))))
   AND (sqlc.narg('scan_status')::text IS NULL OR o.scan_status = sqlc.narg('scan_status')::text)
   AND (sqlc.narg('classification')::text IS NULL
        OR o.classification = sqlc.narg('classification')::text)
   AND (NOT sqlc.arg('scope_person')::bool OR
        (sqlc.narg('aggregate_type')::text IS NULL AND sqlc.narg('aggregate_id')::uuid IS NULL) OR
        sqlc.narg('aggregate_type')::text = 'SERVICE_REQUEST')
   AND (sqlc.narg('aggregate_type')::text IS NULL OR EXISTS (
            SELECT 1 FROM document.link l
             LEFT JOIN service.service_request sr ON sr.tenant_id = l.tenant_id
                  AND sr.id = l.aggregate_id
             WHERE l.tenant_id = o.tenant_id AND l.object_id = o.id
               AND l.aggregate_type = sqlc.narg('aggregate_type')::text
               AND (NOT sqlc.arg('scope_person')::bool OR
                    (l.aggregate_type = 'SERVICE_REQUEST' AND l.document_type_code = 'RECEIPT'
                     AND l.required_permission IS NULL AND sr.person_id = sqlc.narg('scope_person_id')::uuid))
               AND (sqlc.narg('aggregate_id')::uuid IS NULL
                    OR l.aggregate_id = sqlc.narg('aggregate_id')::uuid)))
   AND (sqlc.narg('cursor_created_at')::timestamptz IS NULL
        OR (o.created_at, o.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid))
 ORDER BY o.created_at DESC, o.id DESC
 LIMIT sqlc.arg('page_size');

-- name: FindCleanDocumentByDigest :one
-- Staff reuse an eligible canonical stored copy. A member may reuse only its own
-- clean logical row, including an owned duplicate pointing at canonical bytes;
-- another person's digest is a miss and reserves a new upload.
SELECT o.id, o.object_key, o.bucket, o.classification, o.original_filename, o.content_type,
       o.byte_size, o.sha256, o.scan_status, o.owner_tenant_organization_id, o.owner_person_id,
       o.duplicate_of_object_id, o.uploaded_by, o.uploaded_at, o.purged_at, o.created_at,
       o.row_version
  FROM document.object o
 WHERE o.tenant_id = sqlc.arg('tenant_id')
   AND o.sha256 = sqlc.arg('sha256')
   AND NOT sqlc.arg('scope_denied')::bool
   AND o.scan_status = 'CLEAN'
   AND (sqlc.arg('scope_person')::bool OR o.duplicate_of_object_id IS NULL)
   AND o.purged_at IS NULL
   AND o.purge_pending_at IS NULL
   AND ((sqlc.arg('scope_person')::bool AND o.owner_person_id = sqlc.narg('scope_person_id')::uuid)
        OR (NOT sqlc.arg('scope_person')::bool AND
            (sqlc.narg('scope_ids')::uuid[] IS NULL
             OR o.owner_tenant_organization_id IS NULL
             OR o.owner_tenant_organization_id = ANY(sqlc.narg('scope_ids')::uuid[]))))
 ORDER BY o.created_at DESC, o.id DESC
 LIMIT 1;

-- name: ListDocumentReportProtectionIDs :many
-- Keep both retained and active legacy/manual links. A dangling report ID is
-- returned, never joined away, so the health authority fails closed.
SELECT p.report_id FROM document.medical_report_protection p
 WHERE p.tenant_id = sqlc.arg('tenant_id') AND p.object_id = sqlc.arg('object_id')
UNION
SELECT l.aggregate_id FROM document.link l
 WHERE l.tenant_id = sqlc.arg('tenant_id') AND l.object_id = sqlc.arg('object_id')
   AND l.aggregate_type = 'MEDICAL_REPORT'
ORDER BY report_id;

-- name: ProtectDocumentMedicalReport :exec
INSERT INTO document.medical_report_protection (tenant_id, object_id, report_id)
VALUES (sqlc.arg('tenant_id'), sqlc.arg('object_id'), sqlc.arg('report_id'))
ON CONFLICT DO NOTHING;

-- name: MarkDocumentObjectScanning :execrows
-- What the client claims about bytes the API never saw. The predicate carries PENDING, so
-- a second completeUpload changes nothing and the caller is told so.
UPDATE document.object
   SET byte_size   = sqlc.arg('byte_size'),
       sha256      = sqlc.arg('sha256'),
       scan_status = 'SCANNING'
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND id = sqlc.arg('id')
   AND scan_status = 'PENDING';

-- name: PromoteDocumentObject :execrows
-- The only statement in the schema that writes bucket = 'secure'. Its predicate carries the
-- statuses a verdict may arrive from, and the digest it writes is the one the worker
-- computed from the bytes it scanned.
UPDATE document.object
   SET scan_status = 'CLEAN',
       bucket      = 'secure',
       object_key  = sqlc.arg('object_key'),
       sha256      = sqlc.arg('sha256'),
       byte_size   = sqlc.arg('byte_size')
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND id = sqlc.arg('id')
   AND scan_status IN ('SCANNING','FAILED');

-- name: MarkDocumentObjectDuplicate :execrows
-- The losing side of a race for one digest. It keeps no bytes of its own: it carries the
-- canonical key, so there is one stored file however many rows name it.
UPDATE document.object
   SET scan_status            = 'CLEAN',
       bucket                 = 'secure',
       object_key             = sqlc.arg('object_key'),
       duplicate_of_object_id = sqlc.arg('duplicate_of_object_id'),
       sha256                 = sqlc.arg('sha256'),
       byte_size              = sqlc.arg('byte_size')
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND id = sqlc.arg('id')
   AND scan_status IN ('SCANNING','FAILED');

-- name: MarkDocumentObjectInfected :execrows
-- The bucket stays quarantine and no statement will ever move it: an INFECTED row is a
-- record of an incident, not a file.
UPDATE document.object
   SET scan_status = 'INFECTED',
       sha256      = sqlc.arg('sha256'),
       byte_size   = sqlc.arg('byte_size')
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND id = sqlc.arg('id')
   AND scan_status IN ('SCANNING','FAILED');

-- name: MarkDocumentObjectFailed :execrows
UPDATE document.object
   SET scan_status = 'FAILED'
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND id = sqlc.arg('id')
   AND scan_status IN ('SCANNING','FAILED');

-- name: MarkDocumentObjectPurged :execrows
UPDATE document.object
   SET purged_at = sqlc.arg('purged_at')
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND id = sqlc.arg('id')
   AND purged_at IS NULL;

-- name: ListPurgeableDocuments :many
-- Stored documents older than the cutoff whose bytes are still there. The legal hold is
-- deliberately not part of the predicate: skipping is a decision the sweep makes and
-- reports, not one a WHERE clause makes silently.
SELECT o.id, o.object_key, o.bucket, o.classification, o.original_filename, o.content_type,
       o.byte_size, o.sha256, o.scan_status, o.owner_tenant_organization_id, o.owner_person_id,
       o.duplicate_of_object_id, o.uploaded_by, o.uploaded_at, o.purged_at, o.created_at,
       o.row_version
  FROM document.object o
 WHERE o.tenant_id = sqlc.arg('tenant_id')
   AND o.scan_status = 'CLEAN'
   AND o.purged_at IS NULL
   AND (o.uploaded_at < sqlc.arg('before') OR o.purge_pending_at IS NOT NULL)
   AND (o.purge_pending_at IS NOT NULL OR o.duplicate_of_object_id IS NOT NULL
        OR NOT EXISTS (SELECT 1 FROM document.object alias
                        WHERE alias.tenant_id=o.tenant_id
                          AND alias.duplicate_of_object_id=o.id
                          AND alias.purged_at IS NULL))
 ORDER BY (o.purge_pending_at IS NULL), o.uploaded_at
 LIMIT sqlc.arg('page_size');

-- name: CreateDocumentVersion :one
INSERT INTO document.version (
    tenant_id, object_id, version_no, byte_size, content_type, encryption_key_ref, created_by)
VALUES (sqlc.arg('tenant_id'), sqlc.arg('object_id'), sqlc.arg('version_no'),
        sqlc.arg('byte_size'), sqlc.arg('content_type'), sqlc.narg('encryption_key_ref'),
        sqlc.narg('actor_id'))
RETURNING id, object_id, version_no, byte_size, content_type, encryption_key_ref, created_at;

-- name: GetLatestDocumentVersion :one
SELECT v.id, v.object_id, v.version_no, v.byte_size, v.content_type, v.encryption_key_ref,
       v.created_at
  FROM document.version v
 WHERE v.tenant_id = sqlc.arg('tenant_id')
   AND v.object_id = sqlc.arg('object_id')
 ORDER BY v.version_no DESC
 LIMIT 1;

-- name: CreateDocumentScanResult :one
-- scanned_at is part of the unique key, so two attempts on one version are two rows rather
-- than a conflict: a file that failed and then passed keeps both verdicts.
INSERT INTO document.scan_result (
    tenant_id, object_id, version_id, engine, signature_version, outcome, finding)
VALUES (sqlc.arg('tenant_id'), sqlc.arg('object_id'), sqlc.arg('version_id'),
        sqlc.arg('engine'), sqlc.narg('signature_version'), sqlc.arg('outcome'),
        sqlc.narg('finding'))
RETURNING id, object_id, version_id, engine, signature_version, outcome, finding, scanned_at;

-- name: ListDocumentScanResults :many
SELECT r.id, r.object_id, r.version_id, r.engine, r.signature_version, r.outcome,
       r.finding, r.scanned_at
  FROM document.scan_result r
 WHERE r.tenant_id = sqlc.arg('tenant_id')
   AND r.object_id = sqlc.arg('object_id')
 ORDER BY r.scanned_at DESC, r.id DESC;

-- name: CreateDocumentLink :one
INSERT INTO document.link (
    tenant_id, object_id, aggregate_type, aggregate_id, document_type_code, purpose,
    required_permission, created_by)
VALUES (sqlc.arg('tenant_id'), sqlc.arg('object_id'), sqlc.arg('aggregate_type'),
        sqlc.arg('aggregate_id'), sqlc.arg('document_type_code'), sqlc.narg('purpose'),
        sqlc.narg('required_permission'), sqlc.narg('actor_id'))
RETURNING id, object_id, aggregate_type, aggregate_id, document_type_code, purpose,
          required_permission, created_by, created_at;

-- name: ListDocumentLinks :many
SELECT l.id, l.object_id, l.aggregate_type, l.aggregate_id, l.document_type_code, l.purpose,
       l.required_permission, l.created_by, l.created_at
  FROM document.link l
 WHERE l.tenant_id = sqlc.arg('tenant_id')
   AND l.object_id = sqlc.arg('object_id')
 ORDER BY l.created_at, l.id;

-- name: ListMemberDocumentLinks :many
-- Only the member's supported request receipt links enter metadata projections.
SELECT l.id, l.object_id, l.aggregate_type, l.aggregate_id, l.document_type_code, l.purpose,
       l.required_permission, l.created_by, l.created_at
  FROM document.link l
  JOIN service.service_request sr ON sr.tenant_id = l.tenant_id AND sr.id = l.aggregate_id
 WHERE l.tenant_id = sqlc.arg('tenant_id') AND l.object_id = sqlc.arg('object_id')
   AND l.aggregate_type = 'SERVICE_REQUEST' AND l.document_type_code = 'RECEIPT'
   AND l.required_permission IS NULL AND sr.person_id = sqlc.arg('person_id')
 ORDER BY l.created_at, l.id;

-- name: MemberDocumentRequestAllowed :one
SELECT EXISTS (
    SELECT 1 FROM service.service_request sr
     WHERE sr.tenant_id = sqlc.arg('tenant_id') AND sr.id = sqlc.arg('request_id')
       AND sr.person_id = sqlc.arg('person_id')
) AS allowed;

-- name: DeleteDocumentLink :execrows
DELETE FROM document.link
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND object_id = sqlc.arg('object_id')
   AND id = sqlc.arg('id');

-- name: DeleteMemberDocumentLink :execrows
-- Delete only a persisted supported link to the member's own request.
DELETE FROM document.link l
 USING service.service_request sr
 WHERE l.tenant_id = sqlc.arg('tenant_id') AND l.object_id = sqlc.arg('object_id')
   AND l.id = sqlc.arg('id') AND l.aggregate_type = 'SERVICE_REQUEST'
   AND l.document_type_code = 'RECEIPT' AND l.required_permission IS NULL
   AND sr.tenant_id = l.tenant_id AND sr.id = l.aggregate_id
   AND sr.person_id = sqlc.arg('person_id');

-- name: CreateDocumentLegalHold :one
INSERT INTO document.legal_hold (
    tenant_id, object_id, person_id, aggregate_type, aggregate_id, reason, placed_by)
VALUES (sqlc.arg('tenant_id'), sqlc.narg('object_id'), sqlc.narg('person_id'),
        sqlc.narg('aggregate_type'), sqlc.narg('aggregate_id'), sqlc.arg('reason'),
        sqlc.narg('actor_id'))
RETURNING id, object_id, person_id, aggregate_type, aggregate_id, reason, placed_by,
          placed_at, released_at, released_by, row_version;

-- name: GetDocumentLegalHold :one
SELECT h.id, h.object_id, h.person_id, h.aggregate_type, h.aggregate_id, h.reason,
       h.placed_by, h.placed_at, h.released_at, h.released_by, h.row_version
  FROM document.legal_hold h
 WHERE h.tenant_id = sqlc.arg('tenant_id')
   AND h.id = sqlc.arg('id');

-- name: ReleaseDocumentLegalHold :execrows
-- The expected row_version is part of the predicate, so a stale If-Match releases nothing,
-- and released_at IS NULL means a second release is refused rather than overwriting who
-- lifted the hold first.
UPDATE document.legal_hold
   SET released_at = sqlc.arg('released_at'),
       released_by = sqlc.narg('actor_id')
 WHERE tenant_id = sqlc.arg('tenant_id')
   AND id = sqlc.arg('id')
   AND released_at IS NULL
   AND row_version = sqlc.arg('row_version');

-- name: DocumentHasActiveLegalHold :one
-- Direct, owner-person and linked-aggregate targets all cover the logical object.
SELECT EXISTS (
    SELECT 1
      FROM document.legal_hold h
      JOIN document.object o ON o.tenant_id = h.tenant_id
                            AND o.id = sqlc.arg('object_id')
     WHERE h.tenant_id = sqlc.arg('tenant_id')
       AND h.released_at IS NULL
       AND (h.object_id = sqlc.arg('object_id')
            OR (h.person_id IS NOT NULL AND (
                h.person_id = o.owner_person_id
                OR EXISTS (SELECT 1 FROM document.link l
                    WHERE l.tenant_id=o.tenant_id AND l.object_id=o.id AND (
                        (l.aggregate_type='SERVICE_REQUEST' AND EXISTS (
                            SELECT 1 FROM service.service_request sr WHERE sr.tenant_id=l.tenant_id
                              AND sr.id=l.aggregate_id AND sr.person_id=h.person_id))
                        OR (l.aggregate_type='MEDICAL_REPORT' AND EXISTS (
                            SELECT 1 FROM health.medical_report mr WHERE mr.tenant_id=l.tenant_id
                              AND mr.id=l.aggregate_id AND mr.person_id=h.person_id))
                        OR (l.aggregate_type='CLAIM' AND EXISTS (
                            SELECT 1 FROM claim.claim c WHERE c.tenant_id=l.tenant_id
                              AND c.id=l.aggregate_id AND c.person_id=h.person_id))
                        OR (l.aggregate_type='BOOKING' AND EXISTS (
                            SELECT 1 FROM accommodation.booking b WHERE b.tenant_id=l.tenant_id
                              AND b.id=l.aggregate_id AND b.person_id=h.person_id))
                        OR (l.aggregate_type='HEALTH_CASE' AND EXISTS (
                            SELECT 1 FROM health.health_case hc WHERE hc.tenant_id=l.tenant_id
                              AND hc.id=l.aggregate_id AND hc.person_id=h.person_id))
                        OR (l.aggregate_type='INVOICE' AND EXISTS (
                            SELECT 1 FROM billing.invoice_claim ic JOIN claim.claim c
                              ON c.tenant_id=ic.tenant_id AND c.id=ic.claim_id
                             WHERE ic.tenant_id=l.tenant_id AND ic.invoice_id=l.aggregate_id
                               AND c.person_id=h.person_id))))
                OR EXISTS (SELECT 1 FROM billing.reimbursement r WHERE r.tenant_id=o.tenant_id
                           AND r.receipt_document_id=o.id AND r.person_id=h.person_id)
                OR EXISTS (SELECT 1 FROM service.provision_artifact pa
                           JOIN service.service_request sr ON sr.tenant_id=pa.tenant_id AND sr.id=pa.request_id
                           WHERE pa.tenant_id=o.tenant_id AND pa.document_id=o.id AND sr.person_id=h.person_id)
                OR EXISTS (SELECT 1 FROM service.provision_signature ps
                           JOIN service.provision_artifact pa ON pa.tenant_id=ps.tenant_id AND pa.id=ps.artifact_id
                           JOIN service.service_request sr ON sr.tenant_id=pa.tenant_id AND sr.id=pa.request_id
                           WHERE ps.tenant_id=o.tenant_id AND ps.signed_document_id=o.id AND sr.person_id=h.person_id)
                OR EXISTS (SELECT 1 FROM accommodation.no_show ns
                           JOIN accommodation.booking b ON b.tenant_id=ns.tenant_id AND b.id=ns.booking_id
                           WHERE ns.tenant_id=o.tenant_id AND ns.evidence_document_id=o.id AND b.person_id=h.person_id)
                OR EXISTS (SELECT 1 FROM billing.invoice i JOIN billing.invoice_claim ic
                              ON ic.tenant_id=i.tenant_id AND ic.invoice_id=i.id
                           JOIN claim.claim c ON c.tenant_id=ic.tenant_id AND c.id=ic.claim_id
                           WHERE i.tenant_id=o.tenant_id AND i.document_id=o.id AND c.person_id=h.person_id)
                OR EXISTS (SELECT 1 FROM document.medical_report_protection mp
                           JOIN health.medical_report mr ON mr.tenant_id=mp.tenant_id AND mr.id=mp.report_id
                           WHERE mp.tenant_id=o.tenant_id AND mp.object_id=o.id AND mr.person_id=h.person_id)
                OR EXISTS (SELECT 1 FROM document.invoice_protection ip
                           JOIN billing.invoice_claim ic ON ic.tenant_id=ip.tenant_id AND ic.invoice_id=ip.invoice_id
                           JOIN claim.claim c ON c.tenant_id=ic.tenant_id AND c.id=ic.claim_id
                           WHERE ip.tenant_id=o.tenant_id AND ip.object_id=o.id AND c.person_id=h.person_id)
            ))
            OR (h.aggregate_id IS NOT NULL AND EXISTS (
                    SELECT 1 FROM document.link l
                     WHERE l.tenant_id = h.tenant_id
                       AND l.object_id = sqlc.arg('object_id')
                       AND l.aggregate_type = h.aggregate_type
                       AND l.aggregate_id = h.aggregate_id))
            OR (h.aggregate_type='MEDICAL_REPORT' AND EXISTS (
                    SELECT 1 FROM document.medical_report_protection mp
                     WHERE mp.tenant_id=o.tenant_id AND mp.object_id=o.id AND mp.report_id=h.aggregate_id))
            OR (h.aggregate_type='INVOICE' AND EXISTS (
                    SELECT 1 FROM document.invoice_protection ip
                     WHERE ip.tenant_id=o.tenant_id AND ip.object_id=o.id AND ip.invoice_id=h.aggregate_id))
            OR (h.aggregate_type='INVOICE' AND EXISTS (
                    SELECT 1 FROM billing.invoice i
                     WHERE i.tenant_id=o.tenant_id AND i.document_id=o.id AND i.id=h.aggregate_id))
            OR (h.aggregate_type='EXPORT' AND EXISTS (
                    SELECT 1 FROM report.export e
                     WHERE e.tenant_id=o.tenant_id AND e.document_id=o.id AND e.id=h.aggregate_id))
            OR (h.aggregate_type='BOOKING' AND EXISTS (
                    SELECT 1 FROM accommodation.no_show ns
                     WHERE ns.tenant_id=o.tenant_id AND ns.evidence_document_id=o.id
                       AND ns.booking_id=h.aggregate_id))
            OR (h.aggregate_type='SERVICE_REQUEST' AND EXISTS (
                    SELECT 1 FROM service.provision_artifact pa
                     WHERE pa.tenant_id=o.tenant_id AND pa.document_id=o.id
                       AND pa.request_id=h.aggregate_id))
            OR (h.aggregate_type='SERVICE_REQUEST' AND EXISTS (
                    SELECT 1 FROM service.provision_signature ps
                    JOIN service.provision_artifact pa ON pa.tenant_id=ps.tenant_id AND pa.id=ps.artifact_id
                     WHERE ps.tenant_id=o.tenant_id AND ps.signed_document_id=o.id
                       AND pa.request_id=h.aggregate_id)))
) AS held;

-- name: BookingEvidenceLinkAllowed :one
-- A narrow desk grant never becomes tenant-wide when organization scope is absent.
-- Linking can precede scanning; reportNoShow separately requires retained CLEAN bytes.
SELECT EXISTS (
    SELECT 1
      FROM accommodation.booking b
      JOIN accommodation.property p ON p.tenant_id = b.tenant_id AND p.id = b.property_id
      JOIN document.object o ON o.tenant_id = b.tenant_id AND o.id = sqlc.arg('document_id')
      JOIN document.object stored ON stored.tenant_id = o.tenant_id
           AND stored.id = COALESCE(o.duplicate_of_object_id, o.id)
     WHERE b.tenant_id = sqlc.arg('tenant_id') AND b.id = sqlc.arg('booking_id')
       AND b.status = 'CONFIRMED'
       AND NOT sqlc.arg('scope_denied')::bool
       AND (sqlc.arg('scope_tenant_wide')::bool
            OR p.provider_organization_id = ANY(sqlc.arg('scope_ids')::uuid[]))
       AND o.owner_tenant_organization_id = p.provider_organization_id
       AND stored.owner_tenant_organization_id = p.provider_organization_id
       AND o.classification <> 'HEALTH' AND stored.classification <> 'HEALTH'
       AND o.purged_at IS NULL AND stored.purged_at IS NULL
       AND NOT EXISTS (
           SELECT 1 FROM document.link l WHERE l.tenant_id = o.tenant_id
             AND l.object_id IN (o.id, stored.id) AND l.required_permission IS NOT NULL
       )
) AS allowed;

-- name: BookingEvidenceReceiptProvider :one
-- Receipt replay checks the persisted source/provider without repeating the
-- historical CONFIRMED predicate, since a booking may progress after linking.
SELECT p.provider_organization_id
  FROM accommodation.booking b
  JOIN accommodation.property p ON p.tenant_id = b.tenant_id AND p.id = b.property_id
 WHERE b.tenant_id = sqlc.arg('tenant_id') AND b.id = sqlc.arg('booking_id');

-- name: DocumentExportAuthorities :many
-- An EXPORT link is descriptive and may be absent or stale. The actual report row's
-- document_id is the authority for every export this object can expose.
SELECT e.id, e.kind, e.status, e.provider_organization_id, e.expires_at
  FROM report.export e
 WHERE e.tenant_id = sqlc.arg('tenant_id')
   AND e.document_id = sqlc.arg('document_id');

-- name: RenderedExportLinkSourceAllowed :one
-- The report worker links before MarkExportReady writes document_id. Require the
-- persisted queued/running export and a platform-rendered clean object with the
-- same logical owner; an empty actor context is never a general link credential.
SELECT EXISTS (
    SELECT 1 FROM report.export e
    JOIN document.object o ON o.tenant_id = e.tenant_id AND o.id = sqlc.arg('document_id')
    JOIN document.scan_result sr ON sr.tenant_id = o.tenant_id AND sr.object_id = o.id
    WHERE e.tenant_id = sqlc.arg('tenant_id') AND e.id = sqlc.arg('export_id')
      AND e.kind = sqlc.arg('kind') AND e.status IN ('QUEUED', 'RUNNING')
      AND e.document_id IS NULL
      AND e.provider_organization_id IS NOT DISTINCT FROM o.owner_tenant_organization_id
      AND o.scan_status = 'CLEAN' AND o.purged_at IS NULL
      AND sr.engine = 'kapsora.render' AND sr.outcome = 'CLEAN'
) AS allowed;

-- name: ListDocumentInvoiceProtectionIDs :many
-- Keep dangling targets in the result so application authority fails closed.
SELECT invoice_id FROM (
    SELECT p.invoice_id
      FROM document.invoice_protection p
     WHERE p.tenant_id = sqlc.arg('tenant_id') AND p.object_id = sqlc.arg('object_id')
    UNION
    SELECT l.aggregate_id AS invoice_id
      FROM document.link l
     WHERE l.tenant_id = sqlc.arg('tenant_id') AND l.object_id = sqlc.arg('object_id')
       AND l.aggregate_type = 'INVOICE'
    UNION
    SELECT i.id AS invoice_id
      FROM billing.invoice i
     WHERE i.tenant_id = sqlc.arg('tenant_id') AND i.document_id = sqlc.arg('object_id')
) AS related
ORDER BY invoice_id;

-- name: ProtectDocumentInvoice :exec
INSERT INTO document.invoice_protection (tenant_id, object_id, invoice_id)
VALUES (sqlc.arg('tenant_id'), sqlc.arg('object_id'), sqlc.arg('invoice_id'))
ON CONFLICT DO NOTHING;
