-- Operator-driven synthetic mailbox. No vendor state or fiscal trust verdicts.
INSERT INTO iam.permission(code,description,sensitivity) VALUES
 ('fiscal.mock.manage','Sentetik e-Belge posta kutusu yönetimi','NORMAL')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE fiscal.mock_mailbox (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 provider_organization_id uuid NOT NULL,
 adapter_kind text NOT NULL DEFAULT 'SYNTHETIC' CHECK(adapter_kind='SYNTHETIC'),
 fixture_set text NOT NULL,
 fixture_version integer NOT NULL CHECK(fixture_version>0),
 enabled boolean NOT NULL DEFAULT true,
 committed_sequence integer NOT NULL DEFAULT 0 CHECK(committed_sequence>=0),
 committed_continuation text NOT NULL DEFAULT '',
 row_version bigint NOT NULL DEFAULT 1 CHECK(row_version>0),
 created_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 CONSTRAINT uq_fiscal_mock_mailbox_tenant_id UNIQUE(tenant_id,id),
 CONSTRAINT fk_fiscal_mock_provider FOREIGN KEY(tenant_id,provider_organization_id)
  REFERENCES directory.tenant_organization(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT uq_fiscal_mock_provider_set UNIQUE(tenant_id,provider_organization_id,fixture_set,fixture_version)
);
CREATE INDEX ix_fiscal_mock_mailbox_provider ON fiscal.mock_mailbox(tenant_id,provider_organization_id,id DESC);

-- Provider and catalog identity are fixed once a mailbox has been enrolled.
CREATE FUNCTION fiscal.guard_mock_mailbox_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.id,NEW.tenant_id,NEW.provider_organization_id,NEW.adapter_kind,
     NEW.fixture_set,NEW.fixture_version,NEW.created_by,NEW.created_at)
 IS DISTINCT FROM
    (OLD.id,OLD.tenant_id,OLD.provider_organization_id,OLD.adapter_kind,
     OLD.fixture_set,OLD.fixture_version,OLD.created_by,OLD.created_at) THEN
  RAISE EXCEPTION 'synthetic mailbox identity is immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_mock_mailbox_identity BEFORE UPDATE ON fiscal.mock_mailbox
 FOR EACH ROW EXECUTE FUNCTION fiscal.guard_mock_mailbox_identity();

CREATE TABLE fiscal.mock_entry (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL,
 mailbox_id uuid NOT NULL,
 sequence_no integer NOT NULL CHECK(sequence_no>0),
 envelope_id uuid NOT NULL,
 document_id uuid NOT NULL,
 raw_sha256 bytea NOT NULL CHECK(octet_length(raw_sha256)=32),
 expected_ettn uuid NOT NULL,
 synthetic_received_at timestamptz NOT NULL,
 fixture_key text NOT NULL,
 outcome text NOT NULL DEFAULT 'REGISTERED' CHECK(outcome IN('REGISTERED','IMPORTED','DUPLICATE','CONFLICT','RETRY_PENDING')),
 attempt_count smallint NOT NULL DEFAULT 0 CHECK(attempt_count BETWEEN 0 AND 5),
 next_eligible_at timestamptz,
 safe_error_code text,
 inbox_id uuid,
 continuation_after text NOT NULL DEFAULT '',
 observed_at timestamptz,
 CONSTRAINT uq_fiscal_mock_entry_tenant_id UNIQUE(tenant_id,id),
 CONSTRAINT uq_fiscal_mock_sequence UNIQUE(tenant_id,mailbox_id,sequence_no),
 CONSTRAINT uq_fiscal_mock_envelope UNIQUE(tenant_id,mailbox_id,envelope_id),
 CONSTRAINT fk_fiscal_mock_entry_mailbox FOREIGN KEY(tenant_id,mailbox_id) REFERENCES fiscal.mock_mailbox(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_mock_entry_document FOREIGN KEY(tenant_id,document_id) REFERENCES document.object(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_mock_entry_inbox FOREIGN KEY(tenant_id,inbox_id) REFERENCES fiscal.review_inbox(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_fiscal_mock_entry_outcome CHECK(
  (outcome IN('IMPORTED','DUPLICATE') AND inbox_id IS NOT NULL AND safe_error_code IS NULL AND next_eligible_at IS NULL)
  OR (outcome IN('CONFLICT','RETRY_PENDING') AND inbox_id IS NULL AND safe_error_code IS NOT NULL)
  OR (outcome='REGISTERED' AND inbox_id IS NULL AND safe_error_code IS NULL AND next_eligible_at IS NULL))
);
CREATE INDEX ix_fiscal_mock_entry_page ON fiscal.mock_entry(tenant_id,mailbox_id,sequence_no);

-- Polls update outcomes, but may never replace the enrolled source or fixture.
CREATE FUNCTION fiscal.guard_mock_entry_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.id,NEW.tenant_id,NEW.mailbox_id,NEW.sequence_no,NEW.envelope_id,
     NEW.document_id,NEW.raw_sha256,NEW.expected_ettn,NEW.synthetic_received_at,
     NEW.fixture_key)
 IS DISTINCT FROM
    (OLD.id,OLD.tenant_id,OLD.mailbox_id,OLD.sequence_no,OLD.envelope_id,
     OLD.document_id,OLD.raw_sha256,OLD.expected_ettn,OLD.synthetic_received_at,
     OLD.fixture_key) THEN
  RAISE EXCEPTION 'synthetic mailbox entry identity is immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_mock_entry_identity BEFORE UPDATE ON fiscal.mock_entry
 FOR EACH ROW EXECUTE FUNCTION fiscal.guard_mock_entry_identity();

CREATE TABLE fiscal.mock_run (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL,
 mailbox_id uuid NOT NULL,
 mailbox_version bigint NOT NULL,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 request_key text NOT NULL CHECK(length(request_key) BETWEEN 16 AND 128),
 request_page_size smallint NOT NULL CHECK(request_page_size BETWEEN 1 AND 25),
 starting_sequence integer NOT NULL,
 ending_sequence integer,
 starting_continuation text NOT NULL,
 lease_token uuid NOT NULL,
 lease_expires_at timestamptz NOT NULL,
 status text NOT NULL CHECK(status IN('ACTIVE','COMPLETE','FAILED','INTERRUPTED')),
 safe_error_code text,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 finished_at timestamptz,
 CONSTRAINT uq_fiscal_mock_run_tenant_id UNIQUE(tenant_id,id),
 CONSTRAINT uq_fiscal_mock_run_key UNIQUE(tenant_id,mailbox_id,request_key),
 CONSTRAINT fk_fiscal_mock_run_mailbox FOREIGN KEY(tenant_id,mailbox_id) REFERENCES fiscal.mock_mailbox(tenant_id,id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX uq_fiscal_mock_one_active_run ON fiscal.mock_run(tenant_id,mailbox_id) WHERE status='ACTIVE';

CREATE TABLE fiscal.mock_event (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL,
 mailbox_id uuid NOT NULL,
 entry_id uuid,
 envelope_id uuid,
 action text NOT NULL CHECK(action IN('MAILBOX_CREATE','MAILBOX_ENABLE','MAILBOX_DISABLE','ENROLL','RUN_CLAIM','RUN_COMPLETE','RUN_FAIL','LEASE_RECOVER','IMPORT','DUPLICATE','CONFLICT','RETRY_PENDING')),
 prior_state text,
 new_state text,
 fixture_set text NOT NULL,
 fixture_version integer NOT NULL,
 raw_sha256 bytea,
 attempt_no smallint,
 run_id uuid,
 request_key_hash bytea,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 synthetic_received_at timestamptz,
 CONSTRAINT fk_fiscal_mock_event_mailbox FOREIGN KEY(tenant_id,mailbox_id) REFERENCES fiscal.mock_mailbox(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_mock_event_entry FOREIGN KEY(tenant_id,entry_id) REFERENCES fiscal.mock_entry(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT fk_fiscal_mock_event_run FOREIGN KEY(tenant_id,run_id) REFERENCES fiscal.mock_run(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_fiscal_mock_event_hash CHECK(raw_sha256 IS NULL OR octet_length(raw_sha256)=32),
 CONSTRAINT ck_fiscal_mock_event_key_hash CHECK(request_key_hash IS NULL OR octet_length(request_key_hash)=32)
);
CREATE INDEX ix_fiscal_mock_event_history ON fiscal.mock_event(tenant_id,mailbox_id,observed_at DESC,id DESC);

SELECT platform.enable_tenant_rls('fiscal.mock_mailbox'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_entry'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_run'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_event'::regclass);
SELECT platform.make_append_only('fiscal.mock_event'::regclass);
DO $$ BEGIN
 IF current_setting('kapsora.skip_legacy_grants',true) IS DISTINCT FROM 'on'
    AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
  GRANT SELECT,INSERT,UPDATE ON fiscal.mock_mailbox,fiscal.mock_entry,fiscal.mock_run TO kapsora_app;
  GRANT SELECT,INSERT ON fiscal.mock_event TO kapsora_app;
 END IF;
END $$;
