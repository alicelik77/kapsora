-- A reviewed, immutable member-person invitation. Ordinary invitations remain GENERAL.
ALTER TABLE iam.tenant_invitation
  ADD COLUMN purpose text NOT NULL DEFAULT 'GENERAL' CHECK (purpose IN ('GENERAL','MEMBER')),
  ADD COLUMN member_person_id uuid,
  ADD COLUMN maker_actor_id uuid REFERENCES iam.actor(id) ON DELETE RESTRICT,
  ADD COLUMN maker_membership_id uuid,
  ADD COLUMN maker_verification_method text,
  ADD COLUMN maker_verification_reference text,
  ADD COLUMN checker_actor_id uuid REFERENCES iam.actor(id) ON DELETE RESTRICT,
  ADD COLUMN checker_membership_id uuid,
  ADD COLUMN checker_verification_method text,
  ADD COLUMN checker_verification_reference text,
  ADD COLUMN delivery_channel text NOT NULL DEFAULT 'EMAIL' CHECK (delivery_channel IN ('EMAIL','MANUAL')),
  ADD CONSTRAINT fk_invitation_member_person FOREIGN KEY (tenant_id, member_person_id)
    REFERENCES party.person(tenant_id,id) ON DELETE RESTRICT,
  ADD CONSTRAINT fk_invitation_maker_membership FOREIGN KEY (tenant_id, maker_membership_id)
    REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT,
  ADD CONSTRAINT fk_invitation_checker_membership FOREIGN KEY (tenant_id, checker_membership_id)
    REFERENCES iam.tenant_membership(tenant_id,id) ON DELETE RESTRICT,
  ADD CONSTRAINT ck_invitation_member_intent CHECK (
    (purpose='GENERAL' AND member_person_id IS NULL AND maker_actor_id IS NULL AND checker_actor_id IS NULL)
    OR (purpose='MEMBER' AND member_person_id IS NOT NULL AND maker_actor_id IS NOT NULL
      AND maker_membership_id IS NOT NULL AND maker_verification_method IS NOT NULL
      AND maker_verification_reference IS NOT NULL AND delivery_channel='MANUAL'
      AND (checker_actor_id IS NULL OR (checker_actor_id<>maker_actor_id AND checker_membership_id IS NOT NULL
        AND checker_verification_method IS NOT NULL AND checker_verification_reference IS NOT NULL))));

ALTER TABLE iam.tenant_invitation DROP CONSTRAINT ck_tenant_invitation_contact_state;
ALTER TABLE iam.tenant_invitation ADD CONSTRAINT ck_tenant_invitation_contact_state CHECK (
  (status IN ('PENDING','AWAITING_APPROVAL') AND contact_cipher IS NOT NULL AND contact_hash IS NOT NULL
    AND terminal_at IS NULL AND (purpose='MEMBER' OR proof_digest IS NOT NULL))
  OR (status NOT IN ('PENDING','AWAITING_APPROVAL') AND contact_cipher IS NULL AND contact_hash IS NULL
    AND delivery_cipher IS NULL AND terminal_at IS NOT NULL));
ALTER TABLE iam.tenant_invitation DROP CONSTRAINT tenant_invitation_status_check;
ALTER TABLE iam.tenant_invitation ADD CONSTRAINT tenant_invitation_status_check
  CHECK (status IN ('AWAITING_APPROVAL','PENDING','ACCEPTED','CANCELLED','EXPIRED'));
ALTER TABLE iam.tenant_invitation DROP CONSTRAINT tenant_invitation_delivery_status_check;
ALTER TABLE iam.tenant_invitation ADD CONSTRAINT tenant_invitation_delivery_status_check
  CHECK (delivery_status IN ('QUEUED','SENT','FAILED','CANCELLED','AWAITING_APPROVAL','READY_FOR_HANDOFF','MANUAL_HANDOFF'));
ALTER TABLE iam.tenant_invitation ADD CONSTRAINT ck_invitation_review_state CHECK (
  purpose='GENERAL' OR
  (status='AWAITING_APPROVAL' AND checker_actor_id IS NULL AND proof_digest IS NULL) OR
  status IN ('CANCELLED','EXPIRED') OR
  (status IN ('PENDING','ACCEPTED') AND checker_actor_id IS NOT NULL));
CREATE UNIQUE INDEX uq_invitation_member_target_open
  ON iam.tenant_invitation(tenant_id,member_person_id)
  WHERE purpose='MEMBER' AND status IN ('AWAITING_APPROVAL','PENDING');
DROP INDEX iam.uq_tenant_invitation_pending_contact;
CREATE UNIQUE INDEX uq_tenant_invitation_pending_contact
  ON iam.tenant_invitation(tenant_id,contact_hash)
  WHERE status IN ('AWAITING_APPROVAL','PENDING');
CREATE INDEX ix_invitation_member_person ON iam.tenant_invitation(tenant_id,member_person_id)
  WHERE purpose='MEMBER';

-- A command key records replay without ever persisting the plaintext proof.
CREATE TABLE iam.invitation_command_receipt (
 tenant_id uuid NOT NULL REFERENCES platform.tenant(id) ON DELETE RESTRICT,
 actor_id uuid NOT NULL REFERENCES iam.actor(id) ON DELETE RESTRICT,
 idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 16 AND 128),
 command text NOT NULL CHECK (command IN ('MEMBER_APPROVE','MEMBER_HANDOFF','MEMBER_CANCEL','GENERAL_HANDOFF')),
 invitation_id uuid NOT NULL,
 fingerprint bytea NOT NULL CHECK (octet_length(fingerprint)=32),
 response_json jsonb,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (tenant_id,actor_id,idempotency_key),
 FOREIGN KEY (tenant_id,invitation_id) REFERENCES iam.tenant_invitation(tenant_id,id) ON DELETE RESTRICT
);
SELECT platform.enable_tenant_rls('iam.invitation_command_receipt'::regclass);
SELECT platform.grant_app_schema_usage('iam');

CREATE FUNCTION iam.guard_member_invitation_identity() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.purpose='MEMBER' THEN
   IF NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR NEW.purpose IS DISTINCT FROM OLD.purpose
      OR NEW.member_person_id IS DISTINCT FROM OLD.member_person_id
      OR NEW.maker_actor_id IS DISTINCT FROM OLD.maker_actor_id
      OR NEW.maker_membership_id IS DISTINCT FROM OLD.maker_membership_id
      OR NEW.maker_verification_method IS DISTINCT FROM OLD.maker_verification_method
      OR NEW.maker_verification_reference IS DISTINCT FROM OLD.maker_verification_reference
      OR NEW.delivery_channel IS DISTINCT FROM OLD.delivery_channel
      OR (NEW.status IN ('AWAITING_APPROVAL','PENDING') AND
          (NEW.contact_hash IS DISTINCT FROM OLD.contact_hash OR NEW.contact_cipher IS DISTINCT FROM OLD.contact_cipher))
   THEN RAISE EXCEPTION 'member invitation target or recipient is immutable' USING ERRCODE='23514';
   END IF;
   IF OLD.checker_actor_id IS NOT NULL AND
     (NEW.checker_actor_id IS DISTINCT FROM OLD.checker_actor_id
      OR NEW.checker_membership_id IS DISTINCT FROM OLD.checker_membership_id
      OR NEW.checker_verification_method IS DISTINCT FROM OLD.checker_verification_method
      OR NEW.checker_verification_reference IS DISTINCT FROM OLD.checker_verification_reference)
   THEN RAISE EXCEPTION 'member invitation reviewer is immutable' USING ERRCODE='23514';
   END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_member_invitation_identity BEFORE UPDATE ON iam.tenant_invitation
FOR EACH ROW EXECUTE FUNCTION iam.guard_member_invitation_identity();
