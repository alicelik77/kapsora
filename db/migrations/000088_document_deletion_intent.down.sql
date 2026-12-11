-- Preserve a committed deletion decision across rollback attempts. Removing
-- this column while an intent is unfinished would erase the only retry record.
LOCK TABLE document.object IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM document.object
               WHERE purge_pending_at IS NOT NULL AND purged_at IS NULL) THEN
        RAISE EXCEPTION 'unfinished document purge intent prevents rollback'
            USING ERRCODE = 'check_violation',
                  CONSTRAINT = 'document_unfinished_purge_intent';
    END IF;
END $$;

DROP INDEX IF EXISTS document.ix_document_object_purge_pending;
ALTER TABLE document.object DROP COLUMN IF EXISTS purge_pending_at;
