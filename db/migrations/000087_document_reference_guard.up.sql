-- A document reference is a retention edge. Every writer takes the tenant graph
-- lock before its business rows; these triggers also cover direct SQL writers.
-- The purge_pending_at key is absent until 088. Reading it through to_jsonb keeps
-- this migration independently valid and makes the check effective after 088.
CREATE FUNCTION document.assert_referenceable(p_tenant_id uuid, p_object_id uuid)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE usable boolean;
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('document-retention:' || p_tenant_id::text, 0));
    -- This SELECT runs after any lock wait. Check both the logical object and the
    -- canonical stored object; a live alias cannot resurrect purged bytes.
    SELECT o.purged_at IS NULL AND c.purged_at IS NULL
           AND (to_jsonb(o)->>'purge_pending_at') IS NULL
           AND (to_jsonb(c)->>'purge_pending_at') IS NULL
      INTO usable
      FROM document.object o
      JOIN document.object c ON c.tenant_id=o.tenant_id
       AND c.id=COALESCE(o.duplicate_of_object_id,o.id)
     WHERE o.tenant_id=p_tenant_id AND o.id=p_object_id;
    IF usable IS DISTINCT FROM true THEN
        RAISE EXCEPTION 'document reference is unavailable'
            USING ERRCODE='check_violation', CONSTRAINT='document_reference_unavailable';
    END IF;
END $$;

CREATE FUNCTION document.reference_is_held(p_tenant_id uuid, p_object_id uuid,
    p_aggregate_type text, p_aggregate_id uuid)
RETURNS boolean LANGUAGE sql VOLATILE AS $$
    SELECT EXISTS (
        SELECT 1 FROM document.legal_hold h
        LEFT JOIN document.object o ON o.tenant_id=h.tenant_id AND o.id=p_object_id
        WHERE h.tenant_id=p_tenant_id AND h.released_at IS NULL
          AND (h.object_id=p_object_id OR
               (h.person_id IS NOT NULL AND (
                   h.person_id=o.owner_person_id OR
                   (p_aggregate_type='SERVICE_REQUEST' AND EXISTS (
                       SELECT 1 FROM service.service_request sr WHERE sr.tenant_id=p_tenant_id
                         AND sr.id=p_aggregate_id AND sr.person_id=h.person_id)) OR
                   (p_aggregate_type='MEDICAL_REPORT' AND EXISTS (
                       SELECT 1 FROM health.medical_report mr WHERE mr.tenant_id=p_tenant_id
                         AND mr.id=p_aggregate_id AND mr.person_id=h.person_id)) OR
                   (p_aggregate_type='CLAIM' AND EXISTS (
                       SELECT 1 FROM claim.claim c WHERE c.tenant_id=p_tenant_id
                         AND c.id=p_aggregate_id AND c.person_id=h.person_id)) OR
                   (p_aggregate_type='BOOKING' AND EXISTS (
                       SELECT 1 FROM accommodation.booking b WHERE b.tenant_id=p_tenant_id
                         AND b.id=p_aggregate_id AND b.person_id=h.person_id)) OR
                   (p_aggregate_type='HEALTH_CASE' AND EXISTS (
                       SELECT 1 FROM health.health_case hc WHERE hc.tenant_id=p_tenant_id
                         AND hc.id=p_aggregate_id AND hc.person_id=h.person_id)) OR
                   (p_aggregate_type='INVOICE' AND EXISTS (
                       SELECT 1 FROM billing.invoice_claim ic JOIN claim.claim c
                         ON c.tenant_id=ic.tenant_id AND c.id=ic.claim_id
                        WHERE ic.tenant_id=p_tenant_id AND ic.invoice_id=p_aggregate_id
                          AND c.person_id=h.person_id))
               )) OR
               (p_aggregate_id IS NOT NULL AND h.aggregate_type=p_aggregate_type
                 AND h.aggregate_id=p_aggregate_id))
    )
$$;

-- Known link types retain their exact historic relation in the existing
-- append-only registries, even when the mutable link is later removed.
CREATE FUNCTION document.tg_reference_link() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.tenant_id IS NOT DISTINCT FROM OLD.tenant_id
       AND NEW.object_id IS NOT DISTINCT FROM OLD.object_id
       AND NEW.aggregate_type IS NOT DISTINCT FROM OLD.aggregate_type
       AND NEW.aggregate_id IS NOT DISTINCT FROM OLD.aggregate_id THEN
        RETURN NEW;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        PERFORM pg_advisory_xact_lock(hashtextextended('document-retention:' || OLD.tenant_id::text, 0));
        IF OLD.aggregate_type = 'INVOICE' THEN
            INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id)
            VALUES(OLD.tenant_id,OLD.object_id,OLD.aggregate_id) ON CONFLICT DO NOTHING;
        ELSIF OLD.aggregate_type = 'MEDICAL_REPORT' THEN
            INSERT INTO document.medical_report_protection(tenant_id,object_id,report_id)
            VALUES(OLD.tenant_id,OLD.object_id,OLD.aggregate_id) ON CONFLICT DO NOTHING;
        ELSIF document.reference_is_held(OLD.tenant_id,OLD.object_id,OLD.aggregate_type,OLD.aggregate_id) THEN
            RAISE EXCEPTION 'held document reference cannot be removed'
                USING ERRCODE='check_violation', CONSTRAINT='document_held_reference';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    PERFORM document.assert_referenceable(NEW.tenant_id,NEW.object_id);
    IF NEW.aggregate_type = 'INVOICE' THEN
        INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id)
        VALUES(NEW.tenant_id,NEW.object_id,NEW.aggregate_id) ON CONFLICT DO NOTHING;
    ELSIF NEW.aggregate_type = 'MEDICAL_REPORT' THEN
        INSERT INTO document.medical_report_protection(tenant_id,object_id,report_id)
        VALUES(NEW.tenant_id,NEW.object_id,NEW.aggregate_id) ON CONFLICT DO NOTHING;
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER tg_document_reference_link
BEFORE INSERT OR UPDATE OR DELETE ON document.link
FOR EACH ROW EXECUTE FUNCTION document.tg_reference_link();

-- TG_ARGV: document column, aggregate type, aggregate ID column, historic
-- protection kind. The trigger is installed only on the typed relations below.
CREATE FUNCTION document.tg_direct_reference() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE old_id uuid; new_id uuid; old_tenant uuid; new_tenant uuid;
        old_aggregate uuid; new_aggregate uuid;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        old_id := (to_jsonb(OLD)->>TG_ARGV[0])::uuid;
        old_tenant := OLD.tenant_id;
        old_aggregate := (to_jsonb(OLD)->>TG_ARGV[2])::uuid;
    END IF;
    IF TG_OP <> 'DELETE' THEN
        new_id := (to_jsonb(NEW)->>TG_ARGV[0])::uuid;
        new_tenant := NEW.tenant_id;
        new_aggregate := (to_jsonb(NEW)->>TG_ARGV[2])::uuid;
    END IF;
    IF TG_OP = 'UPDATE' AND old_id IS NOT DISTINCT FROM new_id
       AND old_tenant IS NOT DISTINCT FROM new_tenant
       AND old_aggregate IS NOT DISTINCT FROM new_aggregate THEN
        RETURN NEW;
    END IF;
    IF old_id IS NOT NULL THEN
        PERFORM pg_advisory_xact_lock(hashtextextended('document-retention:' || old_tenant::text, 0));
        IF TG_TABLE_SCHEMA = 'service' AND TG_TABLE_NAME = 'provision_signature' THEN
            SELECT request_id INTO old_aggregate FROM service.provision_artifact
             WHERE tenant_id=old_tenant AND id=old_aggregate;
        END IF;
        IF TG_ARGV[3] = 'INVOICE' THEN
            INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id)
            VALUES(old_tenant,old_id,old_aggregate) ON CONFLICT DO NOTHING;
        ELSIF document.reference_is_held(old_tenant,old_id,TG_ARGV[1],old_aggregate)
           OR (TG_TABLE_SCHEMA='billing' AND TG_TABLE_NAME='reimbursement'
               AND EXISTS (SELECT 1 FROM document.legal_hold h
                   WHERE h.tenant_id=old_tenant AND h.released_at IS NULL
                     AND h.person_id=OLD.person_id)) THEN
            RAISE EXCEPTION 'held document reference cannot be removed'
                USING ERRCODE='check_violation', CONSTRAINT='document_held_reference';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    IF new_id IS NOT NULL THEN
        PERFORM document.assert_referenceable(new_tenant,new_id);
        IF TG_ARGV[3] = 'INVOICE' THEN
            INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id)
            VALUES(new_tenant,new_id,new_aggregate) ON CONFLICT DO NOTHING;
        END IF;
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER tg_invoice_document_reference BEFORE INSERT OR UPDATE OR DELETE ON billing.invoice
FOR EACH ROW EXECUTE FUNCTION document.tg_direct_reference('document_id','INVOICE','id','INVOICE');
CREATE TRIGGER tg_reimbursement_document_reference BEFORE INSERT OR UPDATE OR DELETE ON billing.reimbursement
FOR EACH ROW EXECUTE FUNCTION document.tg_direct_reference('receipt_document_id','SERVICE_REQUEST','service_request_id','');
CREATE TRIGGER tg_no_show_document_reference BEFORE INSERT OR UPDATE OR DELETE ON accommodation.no_show
FOR EACH ROW EXECUTE FUNCTION document.tg_direct_reference('evidence_document_id','BOOKING','booking_id','');
CREATE TRIGGER tg_provision_artifact_document_reference BEFORE INSERT OR UPDATE OR DELETE ON service.provision_artifact
FOR EACH ROW EXECUTE FUNCTION document.tg_direct_reference('document_id','SERVICE_REQUEST','request_id','');
CREATE TRIGGER tg_provision_signature_document_reference BEFORE INSERT OR UPDATE OR DELETE ON service.provision_signature
FOR EACH ROW EXECUTE FUNCTION document.tg_direct_reference('signed_document_id','SERVICE_REQUEST','artifact_id','');
CREATE TRIGGER tg_export_document_reference BEFORE INSERT OR UPDATE OR DELETE ON report.export
FOR EACH ROW EXECUTE FUNCTION document.tg_direct_reference('document_id','EXPORT','id','');

-- Person holds can also reach a document through the person on its typed
-- business target. A later person reassignment must not silently remove that
-- coverage while the document edge itself stays unchanged.
CREATE FUNCTION document.invoice_has_document_reference(p_tenant_id uuid, p_invoice_id uuid)
RETURNS boolean LANGUAGE sql VOLATILE AS $$
    SELECT EXISTS (SELECT 1 FROM billing.invoice i
        WHERE i.tenant_id=p_tenant_id AND i.id=p_invoice_id AND i.document_id IS NOT NULL)
        OR EXISTS (SELECT 1 FROM document.link l
        WHERE l.tenant_id=p_tenant_id AND l.aggregate_type='INVOICE' AND l.aggregate_id=p_invoice_id)
        OR EXISTS (SELECT 1 FROM document.invoice_protection ip
        WHERE ip.tenant_id=p_tenant_id AND ip.invoice_id=p_invoice_id)
$$;

CREATE FUNCTION document.invoice_reference_ids(p_tenant_id uuid, p_invoice_id uuid)
RETURNS SETOF uuid LANGUAGE sql VOLATILE AS $$
    SELECT i.document_id FROM billing.invoice i WHERE i.tenant_id=p_tenant_id
        AND i.id=p_invoice_id AND i.document_id IS NOT NULL
    UNION SELECT l.object_id FROM document.link l WHERE l.tenant_id=p_tenant_id
        AND l.aggregate_type='INVOICE' AND l.aggregate_id=p_invoice_id
    UNION SELECT ip.object_id FROM document.invoice_protection ip
        WHERE ip.tenant_id=p_tenant_id AND ip.invoice_id=p_invoice_id
$$;

CREATE FUNCTION document.assert_target_references_live(p_tenant_id uuid,
    p_target_type text, p_target_id uuid)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE reference_id uuid;
BEGIN
    FOR reference_id IN SELECT DISTINCT l.object_id FROM document.link l
        WHERE l.tenant_id=p_tenant_id AND l.aggregate_type=p_target_type AND l.aggregate_id=p_target_id
    LOOP
        PERFORM document.assert_referenceable(p_tenant_id,reference_id);
    END LOOP;
    IF p_target_type='SERVICE_REQUEST' THEN
        FOR reference_id IN
            SELECT r.receipt_document_id FROM billing.reimbursement r
                WHERE r.tenant_id=p_tenant_id AND r.service_request_id=p_target_id
            UNION SELECT pa.document_id FROM service.provision_artifact pa
                WHERE pa.tenant_id=p_tenant_id AND pa.request_id=p_target_id
            UNION SELECT ps.signed_document_id FROM service.provision_signature ps
                JOIN service.provision_artifact pa ON pa.tenant_id=ps.tenant_id AND pa.id=ps.artifact_id
                WHERE ps.tenant_id=p_tenant_id AND pa.request_id=p_target_id
                  AND ps.signed_document_id IS NOT NULL
        LOOP
            PERFORM document.assert_referenceable(p_tenant_id,reference_id);
        END LOOP;
    ELSIF p_target_type='MEDICAL_REPORT' THEN
        FOR reference_id IN SELECT mp.object_id FROM document.medical_report_protection mp
            WHERE mp.tenant_id=p_tenant_id AND mp.report_id=p_target_id
        LOOP
            PERFORM document.assert_referenceable(p_tenant_id,reference_id);
        END LOOP;
    ELSIF p_target_type='CLAIM' THEN
        FOR reference_id IN SELECT DISTINCT refs.id FROM billing.invoice_claim ic
            CROSS JOIN LATERAL document.invoice_reference_ids(ic.tenant_id,ic.invoice_id) refs(id)
            WHERE ic.tenant_id=p_tenant_id AND ic.claim_id=p_target_id
        LOOP
            PERFORM document.assert_referenceable(p_tenant_id,reference_id);
        END LOOP;
    ELSIF p_target_type='BOOKING' THEN
        FOR reference_id IN SELECT ns.evidence_document_id FROM accommodation.no_show ns
            WHERE ns.tenant_id=p_tenant_id AND ns.booking_id=p_target_id
              AND ns.evidence_document_id IS NOT NULL
        LOOP
            PERFORM document.assert_referenceable(p_tenant_id,reference_id);
        END LOOP;
    END IF;
END $$;

CREATE FUNCTION document.held_person_target_has_edge(p_tenant_id uuid, p_person_id uuid,
    p_target_type text, p_target_id uuid)
RETURNS boolean LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM document.legal_hold h WHERE h.tenant_id=p_tenant_id
        AND h.person_id=p_person_id AND h.released_at IS NULL) THEN
        RETURN false;
    END IF;
    IF p_target_type='SERVICE_REQUEST' THEN
        RETURN EXISTS (SELECT 1 FROM document.link l WHERE l.tenant_id=p_tenant_id
            AND l.aggregate_type='SERVICE_REQUEST' AND l.aggregate_id=p_target_id)
          OR EXISTS (SELECT 1 FROM billing.reimbursement r WHERE r.tenant_id=p_tenant_id
            AND r.service_request_id=p_target_id)
          OR EXISTS (SELECT 1 FROM service.provision_artifact pa WHERE pa.tenant_id=p_tenant_id
            AND pa.request_id=p_target_id)
          OR EXISTS (SELECT 1 FROM service.provision_signature ps
            JOIN service.provision_artifact pa ON pa.tenant_id=ps.tenant_id AND pa.id=ps.artifact_id
            WHERE ps.tenant_id=p_tenant_id AND pa.request_id=p_target_id);
    ELSIF p_target_type='MEDICAL_REPORT' THEN
        RETURN EXISTS (SELECT 1 FROM document.link l WHERE l.tenant_id=p_tenant_id
            AND l.aggregate_type='MEDICAL_REPORT' AND l.aggregate_id=p_target_id)
          OR EXISTS (SELECT 1 FROM document.medical_report_protection mp
            WHERE mp.tenant_id=p_tenant_id AND mp.report_id=p_target_id);
    ELSIF p_target_type='CLAIM' THEN
        RETURN EXISTS (SELECT 1 FROM document.link l WHERE l.tenant_id=p_tenant_id
            AND l.aggregate_type='CLAIM' AND l.aggregate_id=p_target_id)
          OR EXISTS (SELECT 1 FROM billing.invoice_claim ic WHERE ic.tenant_id=p_tenant_id
            AND ic.claim_id=p_target_id
            AND document.invoice_has_document_reference(ic.tenant_id,ic.invoice_id));
    ELSIF p_target_type='BOOKING' THEN
        RETURN EXISTS (SELECT 1 FROM document.link l WHERE l.tenant_id=p_tenant_id
            AND l.aggregate_type='BOOKING' AND l.aggregate_id=p_target_id)
          OR EXISTS (SELECT 1 FROM accommodation.no_show ns WHERE ns.tenant_id=p_tenant_id
            AND ns.booking_id=p_target_id AND ns.evidence_document_id IS NOT NULL);
    ELSIF p_target_type='HEALTH_CASE' THEN
        RETURN EXISTS (SELECT 1 FROM document.link l WHERE l.tenant_id=p_tenant_id
            AND l.aggregate_type='HEALTH_CASE' AND l.aggregate_id=p_target_id);
    END IF;
    RETURN false;
END $$;

CREATE FUNCTION document.tg_held_target_person() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='UPDATE' AND NEW.person_id IS NOT DISTINCT FROM OLD.person_id
       AND NEW.tenant_id IS NOT DISTINCT FROM OLD.tenant_id THEN
        RETURN NEW;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('document-retention:' || OLD.tenant_id::text, 0));
    IF document.held_person_target_has_edge(OLD.tenant_id,OLD.person_id,TG_ARGV[0],OLD.id) THEN
        RAISE EXCEPTION 'held document target person cannot be removed'
            USING ERRCODE='check_violation', CONSTRAINT='document_held_target_person';
    END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    IF EXISTS (SELECT 1 FROM document.legal_hold h WHERE h.tenant_id=NEW.tenant_id
        AND h.person_id=NEW.person_id AND h.released_at IS NULL) THEN
        PERFORM document.assert_target_references_live(NEW.tenant_id,TG_ARGV[0],NEW.id);
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER tg_service_request_held_person BEFORE UPDATE OF person_id,tenant_id OR DELETE ON service.service_request
FOR EACH ROW EXECUTE FUNCTION document.tg_held_target_person('SERVICE_REQUEST');
CREATE TRIGGER tg_medical_report_held_person BEFORE UPDATE OF person_id,tenant_id OR DELETE ON health.medical_report
FOR EACH ROW EXECUTE FUNCTION document.tg_held_target_person('MEDICAL_REPORT');
CREATE TRIGGER tg_claim_held_person BEFORE UPDATE OF person_id,tenant_id OR DELETE ON claim.claim
FOR EACH ROW EXECUTE FUNCTION document.tg_held_target_person('CLAIM');
CREATE TRIGGER tg_booking_held_person BEFORE UPDATE OF person_id,tenant_id OR DELETE ON accommodation.booking
FOR EACH ROW EXECUTE FUNCTION document.tg_held_target_person('BOOKING');
CREATE TRIGGER tg_health_case_held_person BEFORE UPDATE OF person_id,tenant_id OR DELETE ON health.health_case
FOR EACH ROW EXECUTE FUNCTION document.tg_held_target_person('HEALTH_CASE');

CREATE FUNCTION document.tg_invoice_claim_held_person() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE claim_person uuid;
BEGIN
    IF TG_OP='UPDATE' AND NEW.tenant_id IS NOT DISTINCT FROM OLD.tenant_id
       AND NEW.invoice_id IS NOT DISTINCT FROM OLD.invoice_id
       AND NEW.claim_id IS NOT DISTINCT FROM OLD.claim_id THEN
        RETURN NEW;
    END IF;
    IF TG_OP<>'INSERT' THEN
        PERFORM pg_advisory_xact_lock(hashtextextended('document-retention:' || OLD.tenant_id::text, 0));
        SELECT c.person_id INTO claim_person FROM claim.claim c
         WHERE c.tenant_id=OLD.tenant_id AND c.id=OLD.claim_id;
        IF claim_person IS NOT NULL AND document.invoice_has_document_reference(OLD.tenant_id,OLD.invoice_id)
           AND EXISTS (SELECT 1 FROM document.legal_hold h WHERE h.tenant_id=OLD.tenant_id
                       AND h.person_id=claim_person AND h.released_at IS NULL) THEN
            RAISE EXCEPTION 'held invoice allocation cannot be removed'
                USING ERRCODE='check_violation', CONSTRAINT='document_held_invoice_allocation';
        END IF;
    END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('document-retention:' || NEW.tenant_id::text, 0));
    SELECT c.person_id INTO claim_person FROM claim.claim c
     WHERE c.tenant_id=NEW.tenant_id AND c.id=NEW.claim_id;
    IF claim_person IS NOT NULL AND EXISTS (SELECT 1 FROM document.legal_hold h
        WHERE h.tenant_id=NEW.tenant_id AND h.person_id=claim_person AND h.released_at IS NULL) THEN
        PERFORM document.assert_referenceable(NEW.tenant_id,refs.id)
        FROM document.invoice_reference_ids(NEW.tenant_id,NEW.invoice_id) refs(id);
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER tg_invoice_claim_held_person BEFORE INSERT OR UPDATE OR DELETE ON billing.invoice_claim
FOR EACH ROW EXECUTE FUNCTION document.tg_invoice_claim_held_person();

CREATE FUNCTION document.tg_reimbursement_held_person() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='UPDATE' AND NEW.person_id IS NOT DISTINCT FROM OLD.person_id
       AND NEW.tenant_id IS NOT DISTINCT FROM OLD.tenant_id THEN RETURN NEW; END IF;
    IF TG_OP<>'INSERT' THEN
        PERFORM pg_advisory_xact_lock(hashtextextended('document-retention:' || OLD.tenant_id::text, 0));
        IF EXISTS (SELECT 1 FROM document.legal_hold h WHERE h.tenant_id=OLD.tenant_id
            AND h.person_id=OLD.person_id AND h.released_at IS NULL) THEN
            RAISE EXCEPTION 'held reimbursement person cannot be removed'
                USING ERRCODE='check_violation', CONSTRAINT='document_held_reimbursement_person';
        END IF;
    END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('document-retention:' || NEW.tenant_id::text, 0));
    IF EXISTS (SELECT 1 FROM document.legal_hold h WHERE h.tenant_id=NEW.tenant_id
        AND h.person_id=NEW.person_id AND h.released_at IS NULL) THEN
        PERFORM document.assert_referenceable(NEW.tenant_id,NEW.receipt_document_id);
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER tg_reimbursement_held_person BEFORE INSERT OR UPDATE OF person_id,tenant_id OR DELETE ON billing.reimbursement
FOR EACH ROW EXECUTE FUNCTION document.tg_reimbursement_held_person();
