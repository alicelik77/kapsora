-- Simulator-only, fixed 192-hour policy. Dates come from the pinned catalog receipt.
CREATE TABLE fiscal.mock_mailbox_clock (
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 mailbox_id uuid NOT NULL,
 advanced_to timestamptz NOT NULL,
 row_version bigint NOT NULL DEFAULT 1 CHECK(row_version>0),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_by uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 PRIMARY KEY(tenant_id,mailbox_id),
 FOREIGN KEY(tenant_id,mailbox_id) REFERENCES fiscal.mock_mailbox(tenant_id,id) ON DELETE RESTRICT
);
CREATE TABLE fiscal.mock_response_sla (
 id uuid PRIMARY KEY DEFAULT uuidv7(),
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 inbox_id uuid NOT NULL,
 mailbox_id uuid NOT NULL,
 entry_id uuid NOT NULL,
 work_item_id uuid NOT NULL,
 policy_version integer NOT NULL DEFAULT 1 CHECK(policy_version=1),
 received_at timestamptz NOT NULL,
 reminder_at timestamptz NOT NULL,
 due_at timestamptz NOT NULL,
 reminded_at timestamptz,
 overdue_at timestamptz,
 closed_at timestamptz,
 close_reason text CHECK(close_reason IN('ACKNOWLEDGED','CANCELLED')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 row_version bigint NOT NULL DEFAULT 1 CHECK(row_version>0),
 UNIQUE(tenant_id,id), UNIQUE(tenant_id,inbox_id,policy_version), UNIQUE(tenant_id,work_item_id),
 FOREIGN KEY(tenant_id,inbox_id) REFERENCES fiscal.review_inbox(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,mailbox_id) REFERENCES fiscal.mock_mailbox(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,entry_id) REFERENCES fiscal.mock_entry(tenant_id,id) ON DELETE RESTRICT,
 FOREIGN KEY(tenant_id,work_item_id) REFERENCES workflow.work_item(tenant_id,id) ON DELETE RESTRICT,
 CONSTRAINT ck_mock_sla_policy CHECK(reminder_at=received_at+interval '168 hours' AND due_at=received_at+interval '192 hours'),
 CONSTRAINT ck_mock_sla_close CHECK((closed_at IS NULL)=(close_reason IS NULL))
);
CREATE TABLE fiscal.mock_response_sla_event (
 id uuid PRIMARY KEY DEFAULT uuidv7(), tenant_id uuid NOT NULL,
 sla_id uuid NOT NULL, action text NOT NULL CHECK(action IN('START','REMINDER','OVERDUE','CLOSE','CLOCK_ADVANCE')),
 occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(), actor_id uuid REFERENCES iam.actor(id),
 UNIQUE(tenant_id,id), FOREIGN KEY(tenant_id,sla_id) REFERENCES fiscal.mock_response_sla(tenant_id,id) ON DELETE RESTRICT
);
CREATE INDEX ix_mock_sla_sweep ON fiscal.mock_response_sla(tenant_id,mailbox_id,due_at) WHERE closed_at IS NULL;
CREATE UNIQUE INDEX uq_mock_fiscal_work_item ON workflow.work_item(tenant_id,aggregate_type,aggregate_id) WHERE aggregate_type='FISCAL_MOCK_RESPONSE';
CREATE FUNCTION fiscal.guard_mock_sla_provenance() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.tenant_id,NEW.inbox_id,NEW.mailbox_id,NEW.entry_id,NEW.work_item_id,NEW.policy_version,NEW.received_at,NEW.reminder_at,NEW.due_at)
 IS DISTINCT FROM (OLD.tenant_id,OLD.inbox_id,OLD.mailbox_id,OLD.entry_id,OLD.work_item_id,OLD.policy_version,OLD.received_at,OLD.reminder_at,OLD.due_at)
 OR OLD.reminded_at IS NOT NULL AND NEW.reminded_at IS DISTINCT FROM OLD.reminded_at
 OR OLD.overdue_at IS NOT NULL AND NEW.overdue_at IS DISTINCT FROM OLD.overdue_at
 OR OLD.closed_at IS NOT NULL AND (NEW.closed_at IS DISTINCT FROM OLD.closed_at OR NEW.close_reason IS DISTINCT FROM OLD.close_reason)
 THEN RAISE EXCEPTION 'immutable synthetic SLA provenance' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_mock_sla_provenance BEFORE UPDATE ON fiscal.mock_response_sla FOR EACH ROW EXECUTE FUNCTION fiscal.guard_mock_sla_provenance();
CREATE FUNCTION fiscal.guard_mock_clock_advance() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.tenant_id,NEW.mailbox_id) IS DISTINCT FROM (OLD.tenant_id,OLD.mailbox_id)
 OR NEW.advanced_to < OLD.advanced_to OR NEW.row_version <> OLD.row_version+1
 THEN RAISE EXCEPTION 'invalid synthetic clock advance' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_mock_clock_advance BEFORE UPDATE ON fiscal.mock_mailbox_clock FOR EACH ROW EXECUTE FUNCTION fiscal.guard_mock_clock_advance();
SELECT platform.enable_tenant_rls('fiscal.mock_mailbox_clock'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_response_sla'::regclass);
SELECT platform.enable_tenant_rls('fiscal.mock_response_sla_event'::regclass);
SELECT platform.make_append_only('fiscal.mock_response_sla_event'::regclass);
DO $$ BEGIN IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='kapsora_app') THEN
 GRANT SELECT,INSERT,UPDATE ON fiscal.mock_mailbox_clock,fiscal.mock_response_sla TO kapsora_app;
 GRANT SELECT,INSERT ON fiscal.mock_response_sla_event TO kapsora_app;
END IF; END $$;
