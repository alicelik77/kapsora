-- A committed intent survives a crash or object-store failure between the
-- retention decision and physical deletion. Retention retries these rows.
ALTER TABLE document.object
    ADD COLUMN purge_pending_at timestamptz;

CREATE INDEX ix_document_object_purge_pending
    ON document.object (tenant_id, purge_pending_at)
    WHERE purge_pending_at IS NOT NULL AND purged_at IS NULL;
