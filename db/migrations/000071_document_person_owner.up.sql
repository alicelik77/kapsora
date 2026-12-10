-- Each member upload belongs to one immutable logical person, independent of the
-- canonical object that may hold its bytes after scanning and deduplication.
-- Existing objects remain unbound; their ownership cannot be inferred safely.
ALTER TABLE document.object
    ADD COLUMN owner_person_id uuid,
    ADD CONSTRAINT fk_document_object_owner_person
        FOREIGN KEY (tenant_id, owner_person_id)
        REFERENCES party.person (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_document_object_one_owner_kind
        CHECK (owner_person_id IS NULL OR owner_tenant_organization_id IS NULL);

CREATE INDEX ix_document_object_owner_person
    ON document.object (tenant_id, owner_person_id, created_at DESC, id DESC)
    WHERE owner_person_id IS NOT NULL;

CREATE OR REPLACE FUNCTION document.keep_object_person_owner()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.owner_person_id IS DISTINCT FROM OLD.owner_person_id THEN
        RAISE EXCEPTION 'document object person owner is immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER document_object_person_owner_immutable
    BEFORE UPDATE ON document.object
    FOR EACH ROW EXECUTE FUNCTION document.keep_object_person_owner();
