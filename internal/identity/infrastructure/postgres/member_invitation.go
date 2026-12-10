package identitypg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/identity/domain"
	"github.com/celikbros/kapsora/internal/platform/crypto"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// memberAuthority deliberately checks two independent correlated grants. Both are
// tenant scoped: the person directory's current management permission is tenant
// scoped, while a provider or member scope never authorizes onboarding.
func memberAuthority(ctx context.Context, tx pgx.Tx, tenant, actor, membership uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM iam.tenant_membership m JOIN iam.actor a ON a.id=m.actor_id
 WHERE m.tenant_id=$1 AND m.id=$2 AND m.actor_id=$3 AND a.status='ACTIVE'
 AND m.membership_status='ACTIVE' AND m.valid_period @> CURRENT_DATE
 AND EXISTS(SELECT 1 FROM iam.access_grant g JOIN iam.role_permission rp ON rp.tenant_id=g.tenant_id AND rp.role_id=g.role_id
 WHERE g.tenant_id=m.tenant_id AND g.tenant_membership_id=m.id AND g.scope_type='TENANT'
 AND g.valid_period @> clock_timestamp() AND rp.permission_code='identity.user.manage')
 AND EXISTS(SELECT 1 FROM iam.access_grant g
 WHERE g.tenant_id=m.tenant_id AND g.tenant_membership_id=m.id AND g.scope_type='TENANT'
 AND g.valid_period @> clock_timestamp()
 AND EXISTS(SELECT 1 FROM iam.role_permission rp WHERE rp.tenant_id=g.tenant_id AND rp.role_id=g.role_id AND rp.permission_code='member.read')
 AND EXISTS(SELECT 1 FROM iam.role_permission rp WHERE rp.tenant_id=g.tenant_id AND rp.role_id=g.role_id AND rp.permission_code='member.manage'))
 )`, tenant, membership, actor).Scan(&ok)
	return ok, err
}

func (r *InvitationRepository) memberAllowed(ctx context.Context, tx pgx.Tx, rc identity.RequestContext) error {
	if rc.App != identity.AppBackoffice || rc.Principal.ActorType != identity.ActorHuman {
		return identity.ErrPermissionDenied
	}
	ok, err := memberAuthority(ctx, tx, rc.TenantID, rc.Principal.ActorID, rc.MembershipID)
	if err != nil {
		return err
	}
	if !ok {
		return identity.ErrPermissionDenied
	}
	return nil
}

func (r *InvitationRepository) checkInvitationCommandSession(ctx context.Context, tx pgx.Tx, rc identity.RequestContext) error {
	if rc.SessionID == "" {
		return identity.ErrUnauthenticated
	}
	q := sqlcgen.New(tx)
	session, err := q.LockRoleAssignmentSession(ctx, domain.TokenHash(rc.SessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrUnauthenticated
	}
	if err != nil {
		return err
	}
	now, err := q.RoleAssignmentNow(ctx)
	if err != nil {
		return err
	}
	if session.RevokedAt != nil || session.ActorID != rc.Principal.ActorID || !now.Before(session.ExpiresAt) || now.Sub(session.LastSeenAt) > r.idleTimeout {
		return identity.ErrUnauthenticated
	}
	if !session.ActiveTenantID.Valid || session.ActiveTenantID.UUID != rc.TenantID {
		return identity.ErrPermissionDenied
	}
	if session.StepUpUntil == nil || !now.Before(*session.StepUpUntil) {
		return identity.ErrStepUpRequired
	}
	return nil
}

func lockInvitationTenant(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM platform.tenant WHERE id=$1 AND status='ACTIVE' FOR UPDATE`, tenant).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrPermissionDenied
	}
	return err
}

func memberSummary(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (application.MemberInvitationSummary, error) {
	var s application.MemberInvitationSummary
	err := tx.QueryRow(ctx, `SELECT i.id,i.member_person_id,p.first_name||' '||p.last_name,COALESCE(i.masked_recipient,''),
 CASE WHEN i.status IN ('AWAITING_APPROVAL','PENDING') AND i.expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE i.status END,
 i.delivery_channel,CASE WHEN i.status IN ('ACCEPTED','CANCELLED','EXPIRED') THEN i.status
 WHEN i.expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE i.delivery_status END,i.created_at,i.expires_at,i.row_version
 FROM iam.tenant_invitation i JOIN party.person p ON p.tenant_id=i.tenant_id AND p.id=i.member_person_id
 WHERE i.tenant_id=$1 AND i.id=$2 AND i.purpose='MEMBER'`, tenant, id).Scan(&s.InvitationID, &s.PersonID, &s.PersonDisplayName, &s.MaskedRecipient, &s.Status, &s.DeliveryChannel, &s.DeliveryStatus, &s.CreatedAt, &s.ExpiresAt, &s.RowVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, application.ErrInvitationNotFound
	}
	return s, err
}

func memberActions(ctx context.Context, tx pgx.Tx, tenant, id, actor uuid.UUID, status string) (*application.MemberInvitationActions, error) {
	var maker uuid.UUID
	err := tx.QueryRow(ctx, `SELECT maker_actor_id FROM iam.tenant_invitation WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&maker)
	if err != nil {
		return nil, err
	}
	return &application.MemberInvitationActions{Approve: status == "AWAITING_APPROVAL" && maker != actor, Handoff: status == "PENDING", Cancel: status == "AWAITING_APPROVAL" || status == "PENDING"}, nil
}

func (r *InvitationRepository) commandReplay(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, command string, id uuid.UUID, version int64, key, extra string) ([]byte, []byte, error) {
	fingerprint, err := r.index.TenantIndex(ctx, rc.TenantID, crypto.PurposeInvitationCommand, command+"|"+id.String()+"|"+strconv.FormatInt(version, 10)+"|"+extra)
	if err != nil {
		return nil, nil, err
	}
	var existing, response []byte
	err = tx.QueryRow(ctx, `SELECT fingerprint,response_json FROM iam.invitation_command_receipt WHERE tenant_id=$1 AND actor_id=$2 AND idempotency_key=$3`, rc.TenantID, rc.Principal.ActorID, key).Scan(&existing, &response)
	if err == nil {
		if !bytes.Equal(existing, fingerprint) {
			return nil, nil, application.ErrInvitationKeyReused
		}
		if len(response) == 0 {
			return nil, nil, application.ErrInvitationStateConflict
		}
		return nil, response, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	return fingerprint, nil, nil
}

func recordInvitationCommand(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, command string, id uuid.UUID, key string, fingerprint, response []byte) error {
	_, err := tx.Exec(ctx, `INSERT INTO iam.invitation_command_receipt(tenant_id,actor_id,idempotency_key,command,invitation_id,fingerprint,response_json)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, rc.TenantID, rc.Principal.ActorID, key, command, id, fingerprint, response)
	return err
}

func (r *InvitationRepository) MemberOptions(ctx context.Context, rc identity.RequestContext, query string) (application.MemberInvitationOptions, error) {
	out := application.MemberInvitationOptions{ManualEnabled: r.manualEnabled, Persons: []application.MemberInvitationPerson{}}
	if len(query) > 100 {
		return out, application.ErrMemberInvitationInvalid
	}
	err := db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		if err := r.memberAllowed(ctx, tx, rc); err != nil {
			return err
		}
		if len([]rune(strings.TrimSpace(query))) < 2 {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT id,first_name||' '||last_name,row_version FROM party.person
 WHERE tenant_id=$1 AND status='ACTIVE' AND normalized_name ILIKE $2
 ORDER BY normalized_name,id LIMIT 20`, rc.TenantID, "%"+strings.ReplaceAll(strings.ReplaceAll(query, "%", "\\%"), "_", "\\_")+"%")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p application.MemberInvitationPerson
			if err := rows.Scan(&p.PersonID, &p.DisplayName, &p.RowVersion); err != nil {
				return err
			}
			out.Persons = append(out.Persons, p)
		}
		return rows.Err()
	})
	return out, err
}

func (r *InvitationRepository) CreateMember(ctx context.Context, rc identity.RequestContext, in application.MemberInvitationCreate, key string) (application.MemberInvitationSummary, error) {
	var out application.MemberInvitationSummary
	if !rc.StepUpValid {
		return out, identity.ErrStepUpRequired
	}
	if !r.manualEnabled {
		return out, application.ErrInvitationDeliveryDisabled
	}
	email, err := application.NormalizeInvitationEmail(in.RecipientEmail)
	if err != nil {
		return out, err
	}
	if in.PersonID == uuid.Nil || in.DeliveryChannel != "MANUAL" || !in.Verification.Valid() || len(key) < 16 || len(key) > 128 {
		return out, application.ErrMemberInvitationInvalid
	}
	err = db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockInvitationTenant(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		if err := r.checkInvitationCommandSession(ctx, tx, rc); err != nil {
			return err
		}
		if err := r.memberAllowed(ctx, tx, rc); err != nil {
			return err
		}
		personVersionInput := "none"
		if in.ExpectedPersonVersion != nil {
			personVersionInput = strconv.FormatInt(*in.ExpectedPersonVersion, 10)
		}
		fingerprint, err := r.index.TenantIndex(ctx, rc.TenantID, crypto.PurposeInvitationCommand, "v1|member-create|"+in.PersonID.String()+"|"+personVersionInput+"|"+email+"|"+in.DeliveryChannel+"|"+in.Verification.Method+"|"+in.Verification.Reference)
		if err != nil {
			return err
		}
		var prior []byte
		var response []byte
		var created time.Time
		err = tx.QueryRow(ctx, `SELECT fingerprint,response_json,created_at FROM iam.tenant_invitation_create_receipt WHERE tenant_id=$1 AND actor_id=$2 AND idempotency_key=$3`, rc.TenantID, rc.Principal.ActorID, key).Scan(&prior, &response, &created)
		if err == nil && time.Now().Before(created.Add(24*time.Hour)) {
			if !bytes.Equal(prior, fingerprint) {
				return application.ErrInvitationKeyReused
			}
			return json.Unmarshal(response, &out)
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			if _, err = tx.Exec(ctx, `DELETE FROM iam.tenant_invitation_create_receipt WHERE tenant_id=$1 AND actor_id=$2 AND idempotency_key=$3`, rc.TenantID, rc.Principal.ActorID, key); err != nil {
				return err
			}
		}
		var version int64
		var status string
		err = tx.QueryRow(ctx, `SELECT row_version,status FROM party.person WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, rc.TenantID, in.PersonID).Scan(&version, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return application.ErrInvitationUnavailable
		}
		if err != nil {
			return err
		}
		if status != "ACTIVE" {
			return application.ErrInvitationUnavailable
		}
		if in.ExpectedPersonVersion != nil && *in.ExpectedPersonVersion != version {
			return application.ErrInvitationVersionConflict
		}
		var bound bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam.access_grant WHERE tenant_id=$1 AND scope_type='PERSON' AND scope_id=$2)`, rc.TenantID, in.PersonID).Scan(&bound)
		if err != nil {
			return err
		}
		if bound {
			return application.ErrMemberInvitationConflict
		}
		if _, err := canonicalMemberRole(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		// Retire expired same-person intents before the partial unique index arbitrates concurrency.
		_, err = tx.Exec(ctx, `UPDATE iam.tenant_invitation SET status='EXPIRED',terminal_at=clock_timestamp(),contact_cipher=NULL,contact_hash=NULL,
 proof_digest=NULL,delivery_cipher=NULL,delivery_status='CANCELLED' WHERE tenant_id=$1 AND purpose='MEMBER' AND member_person_id=$2
 AND status IN ('AWAITING_APPROVAL','PENDING') AND expires_at<=clock_timestamp()`, rc.TenantID, in.PersonID)
		if err != nil {
			return err
		}
		var competing bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam.tenant_invitation WHERE tenant_id=$1 AND purpose='MEMBER' AND member_person_id=$2 AND status IN ('AWAITING_APPROVAL','PENDING'))`, rc.TenantID, in.PersonID).Scan(&competing)
		if err != nil {
			return err
		}
		if competing {
			return application.ErrMemberInvitationConflict
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		cipher, err := r.cipher.Encrypt(ctx, rc.TenantID, crypto.PurposeInvitationContact, []byte(email))
		if err != nil {
			return err
		}
		hash, err := r.index.TenantIndex(ctx, rc.TenantID, crypto.PurposeInvitationContact, email)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE iam.tenant_invitation SET status='EXPIRED',terminal_at=clock_timestamp(),contact_cipher=NULL,contact_hash=NULL,
 proof_digest=NULL,delivery_cipher=NULL,delivery_status='CANCELLED' WHERE tenant_id=$1 AND contact_hash=$2
 AND status IN ('AWAITING_APPROVAL','PENDING') AND expires_at<=clock_timestamp()`, rc.TenantID, hash)
		if err != nil {
			return err
		}
		var pendingContact bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam.tenant_invitation WHERE tenant_id=$1 AND contact_hash=$2 AND status IN ('AWAITING_APPROVAL','PENDING'))`, rc.TenantID, hash).Scan(&pendingContact)
		if err != nil {
			return err
		}
		if pendingContact {
			return application.ErrInvitationPendingExists
		}
		masked := application.MaskInvitationEmail(email)
		_, err = tx.Exec(ctx, `INSERT INTO iam.tenant_invitation(id,tenant_id,contact_cipher,contact_hash,masked_recipient,status,delivery_status,
 expires_at,purpose,member_person_id,maker_actor_id,maker_membership_id,maker_verification_method,maker_verification_reference,delivery_channel)
 VALUES($1,$2,$3,$4,$5,'AWAITING_APPROVAL','AWAITING_APPROVAL',clock_timestamp()+interval '24 hours','MEMBER',$6,$7,$8,$9,$10,'MANUAL')`, id, rc.TenantID, cipher, hash, masked, in.PersonID, rc.Principal.ActorID, rc.MembershipID, in.Verification.Method, strings.TrimSpace(in.Verification.Reference))
		if err != nil {
			return err
		}
		out, err = memberSummary(ctx, tx, rc.TenantID, id)
		if err != nil {
			return err
		}
		response, err = json.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO iam.tenant_invitation_create_receipt(tenant_id,actor_id,idempotency_key,fingerprint,invitation_id,response_json) VALUES($1,$2,$3,$4,$5,$6)`, rc.TenantID, rc.Principal.ActorID, key, fingerprint, id, response)
		if err != nil {
			return err
		}
		out.Actions = &application.MemberInvitationActions{Approve: false, Handoff: false, Cancel: true}
		return r.audit.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: rc.TenantID, Valid: true}, ActorID: uuid.NullUUID{UUID: rc.Principal.ActorID, Valid: true}, MembershipID: uuid.NullUUID{UUID: rc.MembershipID, Valid: true}, Category: audit.CategoryAdmin, ActionCode: "member_invitation.create", ResourceType: "tenant_invitation", ResourceID: uuid.NullUUID{UUID: id, Valid: true}, Outcome: audit.OutcomeSuccess, Detail: map[string]any{"person_id": in.PersonID.String(), "verification_method": in.Verification.Method, "verification_reference": in.Verification.Reference}})
	})
	return out, err
}

func (r *InvitationRepository) GetMember(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (application.MemberInvitationSummary, error) {
	var out application.MemberInvitationSummary
	err := db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		if err := r.memberAllowed(ctx, tx, rc); err != nil {
			return err
		}
		var err error
		out, err = memberSummary(ctx, tx, rc.TenantID, id)
		if err != nil {
			return err
		}
		var contactCipher []byte
		if err := tx.QueryRow(ctx, `SELECT contact_cipher FROM iam.tenant_invitation WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id).Scan(&contactCipher); err != nil {
			return err
		}
		if len(contactCipher) > 0 {
			plain, err := r.cipher.Decrypt(ctx, rc.TenantID, crypto.PurposeInvitationContact, contactCipher)
			if err != nil {
				return err
			}
			out.RecipientEmail = string(plain)
		}
		out.Actions, err = memberActions(ctx, tx, rc.TenantID, id, rc.Principal.ActorID, out.Status)
		return err
	})
	return out, err
}

func (r *InvitationRepository) ListMembers(ctx context.Context, rc identity.RequestContext, status string, limit int, cursor uuid.UUID) ([]application.MemberInvitationSummary, *string, error) {
	if limit < 1 || limit > 100 {
		return nil, nil, application.ErrMemberInvitationInvalid
	}
	items := []application.MemberInvitationSummary{}
	var next *string
	err := db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		if err := r.memberAllowed(ctx, tx, rc); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT i.id FROM iam.tenant_invitation i WHERE i.tenant_id=$1 AND i.purpose='MEMBER'
	 AND ($2='' OR (CASE WHEN i.status IN ('AWAITING_APPROVAL','PENDING') AND i.expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE i.status END)=$2)
	 AND ($3::uuid='00000000-0000-0000-0000-000000000000' OR (i.created_at,i.id)<
 (SELECT c.created_at,c.id FROM iam.tenant_invitation c WHERE c.tenant_id=$1 AND c.id=$3))
 ORDER BY i.created_at DESC,i.id DESC LIMIT $4`, rc.TenantID, status, cursor, limit+1)
		if err != nil {
			return err
		}
		ids := []uuid.UUID{}
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if len(ids) > limit {
			value := ids[limit-1].String()
			next = &value
			ids = ids[:limit]
		}
		for _, id := range ids {
			s, err := memberSummary(ctx, tx, rc.TenantID, id)
			if err != nil {
				return err
			}
			s.Actions, err = memberActions(ctx, tx, rc.TenantID, id, rc.Principal.ActorID, s.Status)
			if err != nil {
				return err
			}
			items = append(items, s)
		}
		return nil
	})
	return items, next, err
}

func (r *InvitationRepository) ApproveMember(ctx context.Context, rc identity.RequestContext, id uuid.UUID, version int64, v application.MemberVerification, key string) (application.MemberInvitationSummary, error) {
	var out application.MemberInvitationSummary
	if !rc.StepUpValid {
		return out, identity.ErrStepUpRequired
	}
	if !v.Valid() {
		return out, application.ErrMemberInvitationInvalid
	}
	err := db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockInvitationTenant(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		if err := r.checkInvitationCommandSession(ctx, tx, rc); err != nil {
			return err
		}
		if err := r.memberAllowed(ctx, tx, rc); err != nil {
			return err
		}
		fingerprint, replay, err := r.commandReplay(ctx, tx, rc, "MEMBER_APPROVE", id, version, key, v.Method+"|"+v.Reference)
		if err != nil {
			return err
		}
		if len(replay) > 0 {
			return json.Unmarshal(replay, &out)
		}
		var maker, person uuid.UUID
		var status string
		var storedVersion int64
		var expires time.Time
		err = tx.QueryRow(ctx, `SELECT maker_actor_id,member_person_id,status,row_version,expires_at FROM iam.tenant_invitation WHERE tenant_id=$1 AND id=$2 AND purpose='MEMBER' FOR UPDATE`, rc.TenantID, id).Scan(&maker, &person, &status, &storedVersion, &expires)
		if errors.Is(err, pgx.ErrNoRows) {
			return application.ErrInvitationNotFound
		}
		if err != nil {
			return err
		}
		if storedVersion != version {
			return application.ErrInvitationVersionConflict
		}
		if status != "AWAITING_APPROVAL" || !time.Now().Before(expires) || maker == rc.Principal.ActorID {
			return application.ErrInvitationStateConflict
		}
		// The maker's current independent authority and the target must survive review.
		var makerMember uuid.UUID
		err = tx.QueryRow(ctx, `SELECT maker_membership_id FROM iam.tenant_invitation WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id).Scan(&makerMember)
		if err != nil {
			return err
		}
		ok, err := memberAuthority(ctx, tx, rc.TenantID, maker, makerMember)
		if err != nil {
			return err
		}
		if !ok {
			return application.ErrInvitationStateConflict
		}
		if err := eligibleMemberTarget(ctx, tx, rc.TenantID, person); err != nil {
			return err
		}
		if _, err := canonicalMemberRole(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE iam.tenant_invitation SET status='PENDING',delivery_status='READY_FOR_HANDOFF',checker_actor_id=$3,checker_membership_id=$4,
 checker_verification_method=$5,checker_verification_reference=$6 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id, rc.Principal.ActorID, rc.MembershipID, v.Method, strings.TrimSpace(v.Reference))
		if err != nil {
			return err
		}
		out, err = memberSummary(ctx, tx, rc.TenantID, id)
		if err != nil {
			return err
		}
		out.Actions, err = memberActions(ctx, tx, rc.TenantID, id, rc.Principal.ActorID, out.Status)
		if err != nil {
			return err
		}
		stored := out
		stored.Actions = nil
		response, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		if err := recordInvitationCommand(ctx, tx, rc, "MEMBER_APPROVE", id, key, fingerprint, response); err != nil {
			return err
		}
		return r.audit.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: rc.TenantID, Valid: true}, ActorID: uuid.NullUUID{UUID: rc.Principal.ActorID, Valid: true}, MembershipID: uuid.NullUUID{UUID: rc.MembershipID, Valid: true}, Category: audit.CategoryAdmin, ActionCode: "member_invitation.approve", ResourceType: "tenant_invitation", ResourceID: uuid.NullUUID{UUID: id, Valid: true}, Outcome: audit.OutcomeSuccess, Detail: map[string]any{"person_id": person.String(), "verification_method": v.Method, "verification_reference": v.Reference}})
	})
	return out, err
}

func eligibleMemberTarget(ctx context.Context, tx pgx.Tx, tenant, person uuid.UUID) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM party.person WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, person).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.ErrMemberInvitationConflict
	}
	if err != nil {
		return err
	}
	if status != "ACTIVE" {
		return application.ErrMemberInvitationConflict
	}
	var bound bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam.access_grant WHERE tenant_id=$1 AND scope_type='PERSON' AND scope_id=$2)`, tenant, person).Scan(&bound)
	if err != nil {
		return err
	}
	if bound {
		return application.ErrMemberInvitationConflict
	}
	return nil
}

func (r *InvitationRepository) HandoffMember(ctx context.Context, rc identity.RequestContext, id uuid.UUID, version int64, key string) (application.InvitationHandoff, error) {
	var out application.InvitationHandoff
	if !rc.StepUpValid {
		return out, identity.ErrStepUpRequired
	}
	if !r.manualEnabled {
		return out, application.ErrInvitationDeliveryDisabled
	}
	err := db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockInvitationTenant(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		if err := r.checkInvitationCommandSession(ctx, tx, rc); err != nil {
			return err
		}
		if err := r.memberAllowed(ctx, tx, rc); err != nil {
			return err
		}
		fingerprint, _, err := r.commandReplay(ctx, tx, rc, "MEMBER_HANDOFF", id, version, key, "")
		if err != nil {
			return err
		}
		var person, maker, makerMember uuid.UUID
		var checker, checkerMember uuid.NullUUID
		var status string
		var storedVersion int64
		var expires time.Time
		err = tx.QueryRow(ctx, `SELECT member_person_id,maker_actor_id,checker_actor_id,maker_membership_id,checker_membership_id,status,row_version,expires_at FROM iam.tenant_invitation
 WHERE tenant_id=$1 AND id=$2 AND purpose='MEMBER' FOR UPDATE`, rc.TenantID, id).Scan(&person, &maker, &checker, &makerMember, &checkerMember, &status, &storedVersion, &expires)
		if errors.Is(err, pgx.ErrNoRows) {
			return application.ErrInvitationNotFound
		}
		if err != nil {
			return err
		}
		if storedVersion != version {
			return application.ErrInvitationVersionConflict
		}
		if status != "PENDING" || !time.Now().Before(expires) {
			return application.ErrInvitationStateConflict
		}
		if !checker.Valid || !checkerMember.Valid {
			return application.ErrInvitationStateConflict
		}
		for _, a := range [][2]uuid.UUID{{maker, makerMember}, {checker.UUID, checkerMember.UUID}} {
			ok, err := memberAuthority(ctx, tx, rc.TenantID, a[0], a[1])
			if err != nil {
				return err
			}
			if !ok {
				return application.ErrInvitationStateConflict
			}
		}
		if err := eligibleMemberTarget(ctx, tx, rc.TenantID, person); err != nil {
			return err
		}
		if _, err := canonicalMemberRole(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		code, digest, err := application.GenerateInvitationCode(rc.TenantID, id)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `UPDATE iam.tenant_invitation SET proof_digest=$3,delivery_cipher=NULL,delivery_generation=delivery_generation+1,
 delivery_status='MANUAL_HANDOFF' WHERE tenant_id=$1 AND id=$2 RETURNING expires_at,row_version`, rc.TenantID, id, digest).Scan(&out.ExpiresAt, &out.RowVersion)
		if err != nil {
			return err
		}
		out.Code = code
		out.DeliveryChannel = "MANUAL"
		out.DeliveryStatus = "MANUAL_HANDOFF"
		if err := recordInvitationCommand(ctx, tx, rc, "MEMBER_HANDOFF", id, key, fingerprint, nil); err != nil {
			return err
		}
		return r.audit.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: rc.TenantID, Valid: true}, ActorID: uuid.NullUUID{UUID: rc.Principal.ActorID, Valid: true}, MembershipID: uuid.NullUUID{UUID: rc.MembershipID, Valid: true}, Category: audit.CategorySecurity, ActionCode: "member_invitation.handoff", ResourceType: "tenant_invitation", ResourceID: uuid.NullUUID{UUID: id, Valid: true}, Outcome: audit.OutcomeSuccess, Detail: map[string]any{"person_id": person.String(), "generation_rotated": true}})
	})
	return out, err
}

func (r *InvitationRepository) CancelMember(ctx context.Context, rc identity.RequestContext, id uuid.UUID, version int64, key string) (application.MemberInvitationSummary, error) {
	var out application.MemberInvitationSummary
	if !rc.StepUpValid {
		return out, identity.ErrStepUpRequired
	}
	err := db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockInvitationTenant(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		if err := r.checkInvitationCommandSession(ctx, tx, rc); err != nil {
			return err
		}
		if err := r.memberAllowed(ctx, tx, rc); err != nil {
			return err
		}
		fingerprint, replay, err := r.commandReplay(ctx, tx, rc, "MEMBER_CANCEL", id, version, key, "")
		if err != nil {
			return err
		}
		if len(replay) > 0 {
			return json.Unmarshal(replay, &out)
		}
		var storedVersion int64
		var status string
		err = tx.QueryRow(ctx, `SELECT row_version,status FROM iam.tenant_invitation WHERE tenant_id=$1 AND id=$2 AND purpose='MEMBER' FOR UPDATE`, rc.TenantID, id).Scan(&storedVersion, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return application.ErrInvitationNotFound
		}
		if err != nil {
			return err
		}
		if storedVersion != version {
			return application.ErrInvitationVersionConflict
		}
		if status != "PENDING" && status != "AWAITING_APPROVAL" {
			return application.ErrInvitationStateConflict
		}
		_, err = tx.Exec(ctx, `UPDATE iam.tenant_invitation SET status='CANCELLED',terminal_at=clock_timestamp(),contact_cipher=NULL,contact_hash=NULL,proof_digest=NULL,delivery_cipher=NULL,delivery_status='CANCELLED' WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id)
		if err != nil {
			return err
		}
		out, err = memberSummary(ctx, tx, rc.TenantID, id)
		if err != nil {
			return err
		}
		stored := out
		stored.Actions = nil
		response, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		if err := recordInvitationCommand(ctx, tx, rc, "MEMBER_CANCEL", id, key, fingerprint, response); err != nil {
			return err
		}
		return r.audit.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: rc.TenantID, Valid: true}, ActorID: uuid.NullUUID{UUID: rc.Principal.ActorID, Valid: true}, MembershipID: uuid.NullUUID{UUID: rc.MembershipID, Valid: true}, Category: audit.CategoryAdmin, ActionCode: "member_invitation.cancel", ResourceType: "tenant_invitation", ResourceID: uuid.NullUUID{UUID: id, Valid: true}, Outcome: audit.OutcomeSuccess})
	})
	return out, err
}

func (r *InvitationRepository) HandoffGeneral(ctx context.Context, rc identity.RequestContext, id uuid.UUID, version int64, key string) (application.InvitationHandoff, error) {
	var out application.InvitationHandoff
	if !rc.StepUpValid {
		return out, identity.ErrStepUpRequired
	}
	if !r.manualEnabled {
		return out, application.ErrInvitationDeliveryDisabled
	}
	err := db.WithTenantTx(ctx, r.pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockInvitationTenant(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		if err := r.checkInvitationCommandSession(ctx, tx, rc); err != nil {
			return err
		}
		if err := authorizeManageDirectory(ctx, sqlcgen.New(tx), rc); err != nil {
			return err
		}
		fingerprint, _, err := r.commandReplay(ctx, tx, rc, "GENERAL_HANDOFF", id, version, key, "")
		if err != nil {
			return err
		}
		var storedVersion int64
		var status, channel string
		var expires time.Time
		err = tx.QueryRow(ctx, `SELECT row_version,status,delivery_channel,expires_at FROM iam.tenant_invitation WHERE tenant_id=$1 AND id=$2 AND purpose='GENERAL' FOR UPDATE`, rc.TenantID, id).Scan(&storedVersion, &status, &channel, &expires)
		if errors.Is(err, pgx.ErrNoRows) {
			return application.ErrInvitationNotFound
		}
		if err != nil {
			return err
		}
		if storedVersion != version {
			return application.ErrInvitationVersionConflict
		}
		if status != "PENDING" || channel != "MANUAL" || !time.Now().Before(expires) {
			return application.ErrInvitationStateConflict
		}
		code, digest, err := application.GenerateInvitationCode(rc.TenantID, id)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `UPDATE iam.tenant_invitation SET proof_digest=$3,delivery_cipher=NULL,delivery_generation=delivery_generation+1,
   delivery_status='MANUAL_HANDOFF' WHERE tenant_id=$1 AND id=$2 RETURNING expires_at,row_version`, rc.TenantID, id, digest).Scan(&out.ExpiresAt, &out.RowVersion)
		if err != nil {
			return err
		}
		out.Code = code
		out.DeliveryChannel = "MANUAL"
		out.DeliveryStatus = "MANUAL_HANDOFF"
		if err := recordInvitationCommand(ctx, tx, rc, "GENERAL_HANDOFF", id, key, fingerprint, nil); err != nil {
			return err
		}
		return r.audit.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: rc.TenantID, Valid: true}, ActorID: uuid.NullUUID{UUID: rc.Principal.ActorID, Valid: true}, MembershipID: uuid.NullUUID{UUID: rc.MembershipID, Valid: true}, Category: audit.CategorySecurity, ActionCode: "tenant_invitation.handoff", ResourceType: "tenant_invitation", ResourceID: uuid.NullUUID{UUID: id, Valid: true}, Outcome: audit.OutcomeSuccess})
	})
	return out, err
}
