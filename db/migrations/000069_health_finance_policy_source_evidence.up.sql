-- Advisory source metadata belongs to its immutable tenant policy revision.
-- Legacy rows read as an explicit empty array.
CREATE FUNCTION platform.health_finance_source_evidence_valid(doc jsonb, batch_rule boolean)
RETURNS boolean LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE entry jsonb; field text; seen text[] := ARRAY[]::text[]; identity text; link text;
BEGIN
 IF doc IS NULL OR jsonb_typeof(doc)<>'array' OR jsonb_array_length(doc)>16 THEN RETURN false; END IF;
 FOR entry IN SELECT value FROM jsonb_array_elements(doc) LOOP
  IF jsonb_typeof(entry)<>'object' THEN RETURN false; END IF;
  FOR field IN SELECT key FROM jsonb_object_keys(entry) key LOOP
   IF field NOT IN ('sourceId','title','revision','sha256','locator','sourceRuleId','basis','note','url','ruleId') THEN RETURN false; END IF;
  END LOOP;
  IF coalesce(jsonb_typeof(entry->'sourceId')='string',false)=false OR
     coalesce(jsonb_typeof(entry->'title')='string',false)=false OR
     coalesce(jsonb_typeof(entry->'revision')='string',false)=false OR
     coalesce(jsonb_typeof(entry->'sha256')='string',false)=false OR
     coalesce(jsonb_typeof(entry->'locator')='string',false)=false OR
     coalesce(jsonb_typeof(entry->'sourceRuleId')='string',false)=false OR
     coalesce(jsonb_typeof(entry->'basis')='string',false)=false THEN RETURN false; END IF;
  IF (entry->>'sourceId') !~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$' OR
     (entry->>'sourceRuleId') !~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$' OR
     (entry->>'sha256') !~ '^[0-9a-f]{64}$' OR
     (entry->>'basis') NOT IN ('PROJECT_BASELINE','INTERPRETATION','SYNTHETIC') THEN RETURN false; END IF;
  IF char_length(entry->>'title') NOT BETWEEN 1 AND 256 OR char_length(entry->>'revision') NOT BETWEEN 1 AND 128 OR
     char_length(entry->>'locator') NOT BETWEEN 1 AND 256 OR
     (entry->>'title')<>btrim(entry->>'title') OR (entry->>'revision')<>btrim(entry->>'revision') OR
     (entry->>'locator')<>btrim(entry->>'locator') OR
     (entry->>'title') ~ '[[:cntrl:]]' OR (entry->>'revision') ~ '[[:cntrl:]]' OR (entry->>'locator') ~ '[[:cntrl:]]' THEN RETURN false; END IF;
  IF entry ? 'note' THEN
   IF jsonb_typeof(entry->'note')<>'string' OR char_length(entry->>'note')>1000 OR
      (entry->>'note')<>btrim(entry->>'note') OR (entry->>'note') ~ '[[:cntrl:]]' THEN RETURN false; END IF;
  END IF;
  IF (entry->>'basis')='INTERPRETATION' AND coalesce(entry->>'note','')='' THEN RETURN false; END IF;
  IF entry ? 'url' THEN
   IF jsonb_typeof(entry->'url')<>'string' OR char_length(entry->>'url')>2048 OR
      (entry->>'url') !~ '^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[^?#]*)?$' OR
      (entry->>'url') ~ '[[:cntrl:][:space:]]' OR
      octet_length(entry->>'url')<>char_length(entry->>'url') OR
      position('%' in regexp_replace(entry->>'url','%[0-9A-Fa-f]{2}','','g'))>0 THEN RETURN false; END IF;
  END IF;
  IF batch_rule THEN
   IF coalesce(jsonb_typeof(entry->'ruleId')='string',false)=false OR
      (entry->>'ruleId') !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' OR
      (entry->>'ruleId')::uuid='00000000-0000-0000-0000-000000000000'::uuid THEN RETURN false; END IF;
   link := ((entry->>'ruleId')::uuid)::text;
  ELSE
   IF entry ? 'ruleId' THEN RETURN false; END IF;
   link := '';
  END IF;
  identity := link || E'\x1f' || (entry->>'sourceId') || E'\x1f' || (entry->>'sourceRuleId') || E'\x1f' || (entry->>'locator');
  IF identity=ANY(seen) THEN RETURN false; END IF;
  seen := array_append(seen,identity);
 END LOOP;
 RETURN true;
END $$;

ALTER TABLE platform.health_finance_policy_content
 ADD COLUMN source_evidence jsonb NOT NULL DEFAULT '[]'::jsonb,
 ADD CONSTRAINT health_finance_policy_content_source_evidence_array
 CHECK (platform.health_finance_source_evidence_valid(source_evidence,false));

ALTER TABLE platform.health_finance_policy_batch_eligibility_schedule
 ADD COLUMN source_evidence jsonb NOT NULL DEFAULT '[]'::jsonb,
 ADD CONSTRAINT health_finance_policy_batch_eligibility_source_evidence_array
 CHECK (platform.health_finance_source_evidence_valid(source_evidence,true));

CREATE FUNCTION platform.tg_health_finance_schedule_source_owner() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,platform AS $$
DECLARE entry jsonb; current_row platform.health_finance_policy_batch_eligibility_schedule%ROWTYPE;
BEGIN
 SELECT * INTO current_row FROM platform.health_finance_policy_batch_eligibility_schedule
 WHERE tenant_id=NEW.tenant_id AND id=NEW.id;
 IF NOT FOUND OR NOT current_row.sealed THEN RAISE EXCEPTION 'unsealed source schedule' USING ERRCODE='23514'; END IF;
 FOR entry IN SELECT value FROM jsonb_array_elements(current_row.source_evidence) LOOP
  IF NOT EXISTS(SELECT 1 FROM platform.health_finance_policy_batch_eligibility_rule r
   WHERE r.tenant_id=NEW.tenant_id AND r.schedule_id=NEW.id AND r.id=(entry->>'ruleId')::uuid) THEN
   RAISE EXCEPTION 'source evidence rule outside owning schedule' USING ERRCODE='23514';
  END IF;
 END LOOP;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER tg_health_finance_schedule_source_owner
 AFTER INSERT ON platform.health_finance_policy_batch_eligibility_schedule
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
 EXECUTE FUNCTION platform.tg_health_finance_schedule_source_owner();
