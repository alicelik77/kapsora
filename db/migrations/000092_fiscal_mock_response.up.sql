-- Explicitly synthetic response rehearsal. No fiscal or financial verdict.
INSERT INTO iam.permission(code,description,sensitivity) VALUES
 ('fiscal.mock.response.prepare','Sentetik mali yanit hazirla','NORMAL'),
 ('fiscal.mock.response.approve','Sentetik mali yanit onayla','NORMAL')
ON CONFLICT(code) DO NOTHING;

CREATE TABLE fiscal.mock_response (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 inbox_id uuid NOT NULL,
 mailbox_id uuid NOT NULL,
 entry_id uuid NOT NULL,
 provider_organization_id uuid NOT NULL,
 source_sha256 bytea NOT NULL CHECK(octet_length(source_sha256)=32),
 fixture_set text NOT NULL,
 fixture_version integer NOT NULL CHECK(fixture_version>0),
 policy_version integer NOT NULL DEFAULT 1 CHECK(policy_version=1),
 status text NOT NULL DEFAULT 'DRAFT' CHECK(status IN('DRAFT','PENDING_APPROVAL','APPROVED','ACKNOWLEDGED','CANCELLED')),
 decision text CHECK(decision IN('ACCEPT','REJECT')),
 reason_code text CHECK(length(reason_code) BETWEEN 1 AND 64),
 reason_text text CHECK(length(reason_text) BETWEEN 1 AND 500),
 content_revision integer NOT NULL DEFAULT 1 CHECK(content_revision>0),
 submitted_revision integer,
 creator_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 submitter_id uuid REFERENCES iam.actor(id) ON DELETE RESTRICT,
 checker_id uuid REFERENCES iam.actor(id) ON DELETE RESTRICT,
 approved_payload bytea,
 approved_sha256 bytea CHECK(approved_sha256 IS NULL OR octet_length(approved_sha256)=32),
 delivery_key text,
 row_version bigint NOT NULL DEFAULT 1 CHECK(row_version>0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CONSTRAINT uq_mock_response_tenant_id UNIQUE(tenant_id,id),
 CONSTRAINT uq_mock_response_inbox UNIQUE(tenant_id,inbox_id),
 CONSTRAINT uq_mock_response_delivery_key UNIQUE(tenant_id,delivery_key),
 CONSTRAINT fk_mock_response_inbox FOREIGN KEY(tenant_id,inbox_id) REFERENCES fiscal.review_inbox(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_mock_response_mailbox FOREIGN KEY(tenant_id,mailbox_id) REFERENCES fiscal.mock_mailbox(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_mock_response_entry FOREIGN KEY(tenant_id,entry_id) REFERENCES fiscal.mock_entry(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_mock_response_provider FOREIGN KEY(tenant_id,provider_organization_id) REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_mock_response_reason CHECK(decision IS NULL OR (decision='ACCEPT' AND reason_code IS NULL AND reason_text IS NULL) OR (decision='REJECT' AND reason_code IS NOT NULL AND reason_text IS NOT NULL)),
 CONSTRAINT ck_mock_response_submission CHECK(status IN('DRAFT','CANCELLED') OR (decision IS NOT NULL AND submitter_id IS NOT NULL AND submitted_revision=content_revision)),
 CONSTRAINT ck_mock_response_approval CHECK(status NOT IN('APPROVED','ACKNOWLEDGED') OR (checker_id IS NOT NULL AND approved_payload IS NOT NULL AND approved_sha256 IS NOT NULL AND delivery_key IS NOT NULL))
);

CREATE TABLE fiscal.mock_response_editor (
 tenant_id uuid NOT NULL,
 response_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 first_revision integer NOT NULL CHECK(first_revision>0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,response_id,actor_id),
 FOREIGN KEY(tenant_id,response_id) REFERENCES fiscal.mock_response(tenant_id,id) ON DELETE RESTRICT
);

CREATE TABLE fiscal.mock_response_delivery (
 tenant_id uuid NOT NULL,
 response_id uuid NOT NULL,
 attempt_count smallint NOT NULL DEFAULT 0 CHECK(attempt_count BETWEEN 0 AND 10),
 next_eligible_at timestamptz,
 safe_error_code text,
 receipt_id uuid,
 acknowledged_at timestamptz,
 PRIMARY KEY(tenant_id,response_id),
 FOREIGN KEY(tenant_id,response_id) REFERENCES fiscal.mock_response(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_mock_delivery_receipt CHECK((receipt_id IS NULL AND acknowledged_at IS NULL) OR (receipt_id IS NOT NULL AND acknowledged_at IS NOT NULL))
);

CREATE TABLE fiscal.mock_response_adapter_receipt (
 tenant_id uuid NOT NULL,
 delivery_key text NOT NULL,
 payload_sha256 bytea NOT NULL CHECK(octet_length(payload_sha256)=32),
 receipt_id uuid NOT NULL DEFAULT uuidv7(),
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant_id,delivery_key),
 UNIQUE(tenant_id,receipt_id),
 FOREIGN KEY(tenant_id,delivery_key) REFERENCES fiscal.mock_response(tenant_id,delivery_key) ON DELETE RESTRICT
);

CREATE FUNCTION fiscal.guard_mock_response_delivery() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE expected_key text;
BEGIN
 IF NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR NEW.response_id IS DISTINCT FROM OLD.response_id THEN
  RAISE EXCEPTION 'synthetic delivery identity immutable' USING ERRCODE='23000';
 END IF;
 IF OLD.receipt_id IS NOT NULL THEN
  IF NEW.receipt_id IS DISTINCT FROM OLD.receipt_id OR NEW.acknowledged_at IS DISTINCT FROM OLD.acknowledged_at OR
     NEW.attempt_count IS DISTINCT FROM OLD.attempt_count OR NEW.next_eligible_at IS DISTINCT FROM OLD.next_eligible_at OR
     NEW.safe_error_code IS DISTINCT FROM OLD.safe_error_code THEN
   RAISE EXCEPTION 'synthetic receipt immutable' USING ERRCODE='23000';
  END IF;
  RETURN NEW;
 END IF;
 IF NEW.attempt_count<OLD.attempt_count OR NEW.attempt_count>OLD.attempt_count+1 THEN
  RAISE EXCEPTION 'synthetic delivery attempt sequence invalid' USING ERRCODE='23000';
 END IF;
 IF NEW.receipt_id IS NOT NULL THEN
  SELECT delivery_key INTO expected_key FROM fiscal.mock_response WHERE tenant_id=NEW.tenant_id AND id=NEW.response_id;
  IF expected_key IS NULL OR NOT EXISTS(SELECT 1 FROM fiscal.mock_response_adapter_receipt a WHERE a.tenant_id=NEW.tenant_id AND a.delivery_key=expected_key AND a.receipt_id=NEW.receipt_id AND a.recorded_at=NEW.acknowledged_at) THEN
   RAISE EXCEPTION 'synthetic receipt provenance mismatch' USING ERRCODE='23000';
  END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_guard_mock_response_delivery BEFORE UPDATE ON fiscal.mock_response_delivery FOR EACH ROW EXECUTE FUNCTION fiscal.guard_mock_response_delivery();

CREATE TABLE fiscal.mock_response_event (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL,
 response_id uuid NOT NULL,
 action text NOT NULL CHECK(action IN('CREATE','EDIT','SUBMIT','RETURN','CANCEL','APPROVE','DELIVERY_RETRY','ACKNOWLEDGE')),
 prior_status text,
 new_status text NOT NULL,
 content_revision integer NOT NULL,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 safe_code text,
 receipt_id uuid,
 FOREIGN KEY(tenant_id,response_id) REFERENCES fiscal.mock_response(tenant_id,id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX uq_mock_response_ack_event ON fiscal.mock_response_event(tenant_id,response_id) WHERE action='ACKNOWLEDGE';
CREATE INDEX ix_mock_response_event_history ON fiscal.mock_response_event(tenant_id,response_id,occurred_at DESC,id DESC);

CREATE FUNCTION fiscal.guard_mock_response_approved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='INSERT' THEN
  IF NEW.status<>'DRAFT' OR NEW.submitter_id IS NOT NULL OR NEW.checker_id IS NOT NULL OR NEW.approved_payload IS NOT NULL OR NEW.delivery_key IS NOT NULL THEN
   RAISE EXCEPTION 'synthetic response must start as draft' USING ERRCODE='23000';
  END IF;
  RETURN NEW;
 END IF;
 IF NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR NEW.provider_organization_id IS DISTINCT FROM OLD.provider_organization_id OR
    NEW.inbox_id IS DISTINCT FROM OLD.inbox_id OR NEW.mailbox_id IS DISTINCT FROM OLD.mailbox_id OR NEW.entry_id IS DISTINCT FROM OLD.entry_id OR
    NEW.source_sha256 IS DISTINCT FROM OLD.source_sha256 OR NEW.fixture_set IS DISTINCT FROM OLD.fixture_set OR
    NEW.fixture_version IS DISTINCT FROM OLD.fixture_version OR NEW.policy_version IS DISTINCT FROM OLD.policy_version OR
    NEW.creator_id IS DISTINCT FROM OLD.creator_id THEN
    RAISE EXCEPTION 'synthetic response provenance immutable' USING ERRCODE='23000';
 END IF;
 IF NOT ((OLD.status='DRAFT' AND NEW.status IN('DRAFT','PENDING_APPROVAL','CANCELLED')) OR
         (OLD.status='PENDING_APPROVAL' AND NEW.status IN('DRAFT','APPROVED','CANCELLED')) OR
         (OLD.status='APPROVED' AND NEW.status IN('APPROVED','ACKNOWLEDGED')) OR
         (OLD.status='ACKNOWLEDGED' AND NEW.status='ACKNOWLEDGED') OR
         (OLD.status='CANCELLED' AND NEW.status='CANCELLED')) THEN
    RAISE EXCEPTION 'synthetic response state transition forbidden' USING ERRCODE='23000';
 END IF;
 IF OLD.status IN('APPROVED','ACKNOWLEDGED') AND (
  NEW.decision IS DISTINCT FROM OLD.decision OR NEW.reason_code IS DISTINCT FROM OLD.reason_code OR
  NEW.reason_text IS DISTINCT FROM OLD.reason_text OR NEW.content_revision IS DISTINCT FROM OLD.content_revision OR
  NEW.submitted_revision IS DISTINCT FROM OLD.submitted_revision OR NEW.source_sha256 IS DISTINCT FROM OLD.source_sha256 OR
  NEW.approved_payload IS DISTINCT FROM OLD.approved_payload OR NEW.approved_sha256 IS DISTINCT FROM OLD.approved_sha256 OR
  NEW.delivery_key IS DISTINCT FROM OLD.delivery_key OR NEW.creator_id IS DISTINCT FROM OLD.creator_id OR
  NEW.submitter_id IS DISTINCT FROM OLD.submitter_id OR NEW.checker_id IS DISTINCT FROM OLD.checker_id OR
  NEW.entry_id IS DISTINCT FROM OLD.entry_id OR NEW.inbox_id IS DISTINCT FROM OLD.inbox_id OR NEW.mailbox_id IS DISTINCT FROM OLD.mailbox_id
 ) THEN RAISE EXCEPTION 'approved synthetic response immutable' USING ERRCODE='23000'; END IF;
 IF NEW.status IN('APPROVED','ACKNOWLEDGED') AND (NEW.checker_id=NEW.creator_id OR NEW.checker_id=NEW.submitter_id OR EXISTS(
  SELECT 1 FROM fiscal.mock_response_editor e WHERE e.tenant_id=NEW.tenant_id AND e.response_id=NEW.id AND e.actor_id=NEW.checker_id
 )) THEN RAISE EXCEPTION 'synthetic maker checker separation' USING ERRCODE='23000'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_guard_mock_response_approved BEFORE INSERT OR UPDATE ON fiscal.mock_response FOR EACH ROW EXECUTE FUNCTION fiscal.guard_mock_response_approved();

CREATE FUNCTION fiscal.guard_mock_response_editor() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM fiscal.mock_response WHERE tenant_id=NEW.tenant_id AND id=NEW.response_id AND status='DRAFT') THEN
  RAISE EXCEPTION 'synthetic response editor only while draft' USING ERRCODE='23000';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_guard_mock_response_editor BEFORE INSERT ON fiscal.mock_response_editor FOR EACH ROW EXECUTE FUNCTION fiscal.guard_mock_response_editor();

SELECT platform.enable_tenant_rls('fiscal.mock_response'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_response_editor'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_response_delivery'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_response_adapter_receipt'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_response_event'::regclass);
SELECT platform.make_append_only('fiscal.mock_response_editor'::regclass);
SELECT platform.make_append_only('fiscal.mock_response_adapter_receipt'::regclass);
SELECT platform.make_append_only('fiscal.mock_response_event'::regclass);
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on' AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT,UPDATE ON fiscal.mock_response,fiscal.mock_response_delivery TO kapsora_app;
  GRANT SELECT,INSERT ON fiscal.mock_response_editor,fiscal.mock_response_adapter_receipt,fiscal.mock_response_event TO kapsora_app;
 END IF;
END $$;
