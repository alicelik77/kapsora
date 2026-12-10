package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/fiscal/gateway"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/outbox"
)

const PermissionMockResponsePrepare = "fiscal.mock.response.prepare"
const PermissionMockResponseApprove = "fiscal.mock.response.approve"
const MockResponseOutboxType = "fiscal.mock_response.approved"

var ErrMockResponse = errors.New("synthetic response unavailable")
var ErrMockResponseConflict = errors.New("synthetic response conflict")
var ErrMockResponseVersion = errors.New("synthetic response version mismatch")
var ErrMockResponseSeparation = errors.New("synthetic response maker checker separation")
var ErrMockResponseIneligible = errors.New("synthetic response source ineligible")

// ResponseActorAuthority resolves current active HUMAN actor, active membership,
// and app-eligible current grants in the caller's transaction. It must lock
// the actor/membership/grant/role-permission rows against concurrent revocation
// until SendResponseTx commits. A captured browser context is not authority.
type ResponseActorAuthority interface {
	ResolveResponseActorTx(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) (identity.RequestContext, error)
}
type MockResponseService struct {
	inbox     *Service
	port      gateway.ResponsePort
	authority ResponseActorAuthority
	enabled   func() bool
	now       func() time.Time
	sla       *MockSLAService
}

func (s *MockResponseService) AttachMockSLA(sla *MockSLAService) { s.sla = sla }

func NewMockResponseService(inbox *Service, port gateway.ResponsePort, authority ResponseActorAuthority, enabled func() bool, now func() time.Time) (*MockResponseService, error) {
	if inbox == nil || port == nil || enabled == nil {
		return nil, errors.New("mock response requires inbox, port, and runtime gate")
	}
	if now == nil {
		now = time.Now
	}
	return &MockResponseService{inbox: inbox, port: port, authority: authority, enabled: enabled, now: now}, nil
}

type MockResponse struct {
	ID, InboxID, MailboxID, EntryID, ProviderOrganizationID            uuid.UUID
	SourceSHA256, FixtureSet, Status, Decision, ReasonCode, ReasonText string
	DeliveryKey                                                        string `json:"-"`
	FixtureVersion, PolicyVersion, ContentRevision                     int
	SubmittedRevision                                                  *int
	CreatorID                                                          uuid.UUID
	SubmitterID, CheckerID                                             *uuid.UUID
	ApprovedSHA256                                                     string
	RowVersion                                                         int64
	CreatedAt, UpdatedAt                                               time.Time
	ReceiptID                                                          *uuid.UUID
	AcknowledgedAt                                                     *time.Time
	AttemptCount                                                       int
	NextEligibleAt                                                     *time.Time
	SafeErrorCode                                                      string
}
type MockResponseContent struct{ Decision, ReasonCode, ReasonText string }

func responseContent(in MockResponseContent) (MockResponseContent, error) {
	in.Decision = strings.TrimSpace(in.Decision)
	in.ReasonCode = strings.TrimSpace(in.ReasonCode)
	in.ReasonText = strings.TrimSpace(in.ReasonText)
	if in.Decision != "ACCEPT" && in.Decision != "REJECT" {
		return in, ErrInvalid
	}
	if in.Decision == "ACCEPT" {
		if in.ReasonCode != "" || in.ReasonText != "" {
			return in, ErrInvalid
		}
	} else if len(in.ReasonCode) < 1 || len(in.ReasonCode) > 64 || len(in.ReasonText) < 1 || len(in.ReasonText) > 500 {
		return in, ErrInvalid
	}
	return in, nil
}
func responseAuthorized(rc identity.RequestContext, provider uuid.UUID, permission string) bool {
	return rc.App == identity.AppBackoffice && allowed(rc, PermissionMockManage, provider) && allowed(rc, PermissionRead, provider) && allowed(rc, permission, provider)
}
func (s *MockResponseService) runtime() error {
	if !s.enabled() {
		return ErrMockResponse
	}
	return nil
}

const responseColumns = `r.id,r.inbox_id,r.mailbox_id,r.entry_id,r.provider_organization_id,encode(r.source_sha256,'hex'),r.fixture_set,r.fixture_version,r.policy_version,r.status,coalesce(r.decision,''),coalesce(r.reason_code,''),coalesce(r.reason_text,''),r.content_revision,r.submitted_revision,r.creator_id,r.submitter_id,r.checker_id,coalesce(encode(r.approved_sha256,'hex'),''),coalesce(r.delivery_key,''),r.row_version,r.created_at,r.updated_at,d.receipt_id,d.acknowledged_at,d.attempt_count,d.next_eligible_at,coalesce(d.safe_error_code,'')`

func scanMockResponse(row interface{ Scan(...any) error }) (MockResponse, error) {
	var r MockResponse
	err := row.Scan(&r.ID, &r.InboxID, &r.MailboxID, &r.EntryID, &r.ProviderOrganizationID, &r.SourceSHA256, &r.FixtureSet, &r.FixtureVersion, &r.PolicyVersion, &r.Status, &r.Decision, &r.ReasonCode, &r.ReasonText, &r.ContentRevision, &r.SubmittedRevision, &r.CreatorID, &r.SubmitterID, &r.CheckerID, &r.ApprovedSHA256, &r.DeliveryKey, &r.RowVersion, &r.CreatedAt, &r.UpdatedAt, &r.ReceiptID, &r.AcknowledgedAt, &r.AttemptCount, &r.NextEligibleAt, &r.SafeErrorCode)
	return r, err
}
func (s *MockResponseService) load(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID, lock bool) (MockResponse, error) {
	q := `SELECT ` + responseColumns + ` FROM fiscal.mock_response r JOIN fiscal.mock_response_delivery d ON d.tenant_id=r.tenant_id AND d.response_id=r.id WHERE r.tenant_id=$1 AND r.id=$2`
	if lock {
		q += ` FOR UPDATE OF r,d`
	}
	r, e := scanMockResponse(tx.QueryRow(ctx, q, tenant, id))
	if errors.Is(e, pgx.ErrNoRows) {
		return r, ErrMockResponse
	}
	return r, e
}
func (s *MockResponseService) event(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, r MockResponse, action, prior, next, code string) error {
	_, e := tx.Exec(ctx, `INSERT INTO fiscal.mock_response_event(tenant_id,response_id,action,prior_status,new_status,content_revision,actor_id,occurred_at,safe_code) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, rc.TenantID, r.ID, action, nullableCode(prior), next, r.ContentRevision, rc.Principal.ActorID, s.now(), nullableCode(code))
	if e != nil {
		return e
	}
	return s.inbox.audit.Record(ctx, tx, audit.Event{TenantID: uuid.NullUUID{UUID: rc.TenantID, Valid: true}, ActorID: uuid.NullUUID{UUID: rc.Principal.ActorID, Valid: true}, MembershipID: uuid.NullUUID{UUID: rc.MembershipID, Valid: rc.MembershipID != uuid.Nil}, Category: audit.CategoryBusiness, ActionCode: "fiscal.mock.response." + strings.ToLower(action), ResourceType: "FISCAL_MOCK_RESPONSE", ResourceID: uuid.NullUUID{UUID: r.ID, Valid: true}, Outcome: audit.OutcomeSuccess, Detail: map[string]any{"inbox_id": r.InboxID, "content_revision": r.ContentRevision, "status": next}})
}
func (s *MockResponseService) source(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, r MockResponse) error {
	if e := activeProvider(ctx, tx, rc.TenantID, r.ProviderOrganizationID); e != nil {
		if errors.Is(e, ErrMockMailbox) {
			return ErrMockResponse
		}
		return e
	}
	item, e := s.inbox.get(ctx, tx, rc, r.InboxID, false)
	if e != nil {
		if errors.Is(e, ErrNotFound) || errors.Is(e, ErrSource) || errors.Is(e, identity.ErrPermissionDenied) {
			return ErrMockResponse
		}
		return e
	}
	if item.ProviderOrganizationID != r.ProviderOrganizationID || item.RawSHA256 != r.SourceSHA256 || item.ProfileID != "TICARIFATURA" {
		return ErrMockResponse
	}
	var document uuid.UUID
	var hash string
	var ettn uuid.UUID
	var outcome string
	var fixtureKey string
	var envelope uuid.UUID
	e = tx.QueryRow(ctx, `SELECT e.document_id,encode(e.raw_sha256,'hex'),e.expected_ettn,e.outcome,e.fixture_key,e.envelope_id FROM fiscal.mock_entry e JOIN fiscal.mock_mailbox m ON m.tenant_id=e.tenant_id AND m.id=e.mailbox_id WHERE e.tenant_id=$1 AND e.id=$2 AND e.mailbox_id=$3 AND e.inbox_id=$7 AND m.provider_organization_id=$4 AND m.fixture_set=$5 AND m.fixture_version=$6`, rc.TenantID, r.EntryID, r.MailboxID, r.ProviderOrganizationID, r.FixtureSet, r.FixtureVersion, r.InboxID).Scan(&document, &hash, &ettn, &outcome, &fixtureKey, &envelope)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if e != nil || hash != r.SourceSHA256 || ettn != item.XMLUUID || (outcome != "IMPORTED" && outcome != "DUPLICATE") {
		return ErrMockResponse
	}
	if r.FixtureSet != mock.FixtureSet || r.FixtureVersion != mock.FixtureVersion {
		return ErrMockResponse
	}
	fixture, _, e := mock.Lookup(fixtureKey)
	if e != nil || fixture.EnvelopeID != envelope || fixture.ETTN != ettn || fixture.SHA256 != hash {
		return ErrMockResponse
	}
	if e = s.inbox.sourceAllowed(ctx, tx, rc, document); e != nil {
		if errors.Is(e, ErrSource) || errors.Is(e, identity.ErrPermissionDenied) {
			return ErrMockResponse
		}
		return e
	}
	var storedHash string
	e = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, document).Scan(&storedHash)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if e != nil || storedHash != r.SourceSHA256 {
		return ErrMockResponse
	}
	e = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, item.DocumentID).Scan(&storedHash)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if e != nil || storedHash != r.SourceSHA256 {
		return ErrMockResponse
	}
	return nil
}
func responseMailboxEnabled(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, r MockResponse) error {
	var enabled bool
	if e := tx.QueryRow(ctx, `SELECT enabled FROM fiscal.mock_mailbox WHERE tenant_id=$1 AND id=$2`, tenant, r.MailboxID).Scan(&enabled); e != nil {
		return e
	}
	if !enabled {
		return ErrMockResponseConflict
	}
	return nil
}
func (s *MockResponseService) eligible(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, inboxID uuid.UUID) (MockResponse, error) {
	var r MockResponse
	item, e := s.inbox.get(ctx, tx, rc, inboxID, false)
	if e != nil {
		return r, ErrMockResponse
	}
	if item.ProfileID != "TICARIFATURA" {
		return r, ErrMockResponseIneligible
	}
	if e = activeProvider(ctx, tx, rc.TenantID, item.ProviderOrganizationID); e != nil {
		return r, ErrMockResponse
	}
	var fixtureKey string
	var envelope uuid.UUID
	e = tx.QueryRow(ctx, `SELECT e.id,e.mailbox_id,m.fixture_set,m.fixture_version,e.fixture_key,e.envelope_id FROM fiscal.mock_entry e JOIN fiscal.mock_mailbox m ON m.tenant_id=e.tenant_id AND m.id=e.mailbox_id WHERE e.tenant_id=$1 AND e.inbox_id=$2 AND e.expected_ettn=$3 AND e.raw_sha256=decode($4,'hex') AND e.outcome IN('IMPORTED','DUPLICATE') AND m.provider_organization_id=$5 AND m.enabled ORDER BY e.synthetic_received_at,e.sequence_no,e.id LIMIT 1`, rc.TenantID, inboxID, item.XMLUUID, item.RawSHA256, item.ProviderOrganizationID).Scan(&r.EntryID, &r.MailboxID, &r.FixtureSet, &r.FixtureVersion, &fixtureKey, &envelope)
	if errors.Is(e, pgx.ErrNoRows) {
		return r, ErrMockResponseIneligible
	}
	if e != nil {
		return r, e
	}
	if r.FixtureSet != mock.FixtureSet || r.FixtureVersion != mock.FixtureVersion {
		return r, ErrMockResponseIneligible
	}
	fixture, _, e := mock.Lookup(fixtureKey)
	if e != nil || fixture.EnvelopeID != envelope || fixture.ETTN != item.XMLUUID || fixture.SHA256 != item.RawSHA256 {
		return r, ErrMockResponseIneligible
	}
	r.InboxID = inboxID
	r.ProviderOrganizationID = item.ProviderOrganizationID
	r.SourceSHA256 = item.RawSHA256
	if e = s.inbox.sourceAllowed(ctx, tx, rc, item.DocumentID); e != nil {
		return r, ErrMockResponse
	}
	var currentHash string
	e = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, item.DocumentID).Scan(&currentHash)
	if e != nil || currentHash != item.RawSHA256 {
		return r, ErrMockResponse
	}
	var enrolledDocument uuid.UUID
	e = tx.QueryRow(ctx, `SELECT document_id FROM fiscal.mock_entry WHERE tenant_id=$1 AND id=$2`, rc.TenantID, r.EntryID).Scan(&enrolledDocument)
	if e != nil {
		return r, ErrMockResponse
	}
	if e = s.inbox.sourceAllowed(ctx, tx, rc, enrolledDocument); e != nil {
		return r, ErrMockResponse
	}
	e = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, rc.TenantID, enrolledDocument).Scan(&currentHash)
	if e != nil || currentHash != item.RawSHA256 {
		return r, ErrMockResponse
	}
	return r, nil
}
func (s *MockResponseService) Get(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (MockResponse, error) {
	var out MockResponse
	if e := s.runtime(); e != nil {
		return out, e
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		out, e = s.load(ctx, tx, rc.TenantID, id, false)
		if e != nil {
			return e
		}
		if current.App != identity.AppBackoffice || !allowed(current, PermissionMockManage, out.ProviderOrganizationID) || !allowed(current, PermissionRead, out.ProviderOrganizationID) {
			return ErrMockResponse
		}
		return s.source(ctx, tx, current, out)
	})
	return out, e
}
func (s *MockResponseService) Create(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID, content MockResponseContent) (MockResponse, error) {
	return s.create(ctx, rc, inboxID, nil, content)
}
func (s *MockResponseService) CreateAtInboxVersion(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID, expected int64, content MockResponseContent) (MockResponse, error) {
	if expected < 1 {
		return MockResponse{}, ErrInvalid
	}
	return s.create(ctx, rc, inboxID, &expected, content)
}
func (s *MockResponseService) create(ctx context.Context, rc identity.RequestContext, inboxID uuid.UUID, expected *int64, content MockResponseContent) (MockResponse, error) {
	var out MockResponse
	if e := s.runtime(); e != nil {
		return out, e
	}
	content, e := responseContent(content)
	if e != nil {
		return out, e
	}
	e = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		base, e := s.eligible(ctx, tx, current, inboxID)
		if e != nil {
			return e
		}
		if !responseAuthorized(current, base.ProviderOrganizationID, PermissionMockResponsePrepare) {
			return ErrForbidden
		}
		if expected != nil {
			var version int64
			if e = tx.QueryRow(ctx, `SELECT row_version FROM fiscal.review_inbox WHERE tenant_id=$1 AND id=$2`, rc.TenantID, inboxID).Scan(&version); e != nil {
				return ErrMockResponse
			}
			if version != *expected {
				return ErrMockResponseVersion
			}
		}
		var id uuid.UUID
		e = tx.QueryRow(ctx, `INSERT INTO fiscal.mock_response(tenant_id,inbox_id,mailbox_id,entry_id,provider_organization_id,source_sha256,fixture_set,fixture_version,decision,reason_code,reason_text,creator_id) VALUES($1,$2,$3,$4,$5,decode($6,'hex'),$7,$8,$9,$10,$11,$12) ON CONFLICT(tenant_id,inbox_id) DO NOTHING RETURNING id`, rc.TenantID, inboxID, base.MailboxID, base.EntryID, base.ProviderOrganizationID, base.SourceSHA256, base.FixtureSet, base.FixtureVersion, content.Decision, nullableCode(content.ReasonCode), nullableCode(content.ReasonText), current.Principal.ActorID).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrMockResponseConflict
		}
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_delivery(tenant_id,response_id) VALUES($1,$2)`, rc.TenantID, id); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_editor(tenant_id,response_id,actor_id,first_revision) VALUES($1,$2,$3,1)`, rc.TenantID, id, current.Principal.ActorID); e != nil {
			return e
		}
		out, e = s.load(ctx, tx, rc.TenantID, id, false)
		if e != nil {
			return e
		}
		return s.event(ctx, tx, current, out, "CREATE", "", "DRAFT", "")
	})
	return out, e
}
func (s *MockResponseService) Edit(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64, content MockResponseContent) (MockResponse, error) {
	var out MockResponse
	if e := s.runtime(); e != nil {
		return out, e
	}
	content, e := responseContent(content)
	if e != nil {
		return out, e
	}
	e = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		out, e = s.load(ctx, tx, rc.TenantID, id, true)
		if e != nil {
			return e
		}
		if !responseAuthorized(current, out.ProviderOrganizationID, PermissionMockResponsePrepare) {
			return ErrForbidden
		}
		if e = s.source(ctx, tx, current, out); e != nil {
			return e
		}
		if out.RowVersion != expected {
			return ErrMockResponseVersion
		}
		if out.Status != "DRAFT" {
			return ErrMockResponseConflict
		}
		out.Decision = content.Decision
		out.ReasonCode = content.ReasonCode
		out.ReasonText = content.ReasonText
		out.ContentRevision++
		out.RowVersion++
		out.UpdatedAt = s.now()
		_, e = tx.Exec(ctx, `UPDATE fiscal.mock_response SET decision=$3,reason_code=$4,reason_text=$5,content_revision=$6,row_version=$7,updated_at=$8 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id, content.Decision, nullableCode(content.ReasonCode), nullableCode(content.ReasonText), out.ContentRevision, out.RowVersion, out.UpdatedAt)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO fiscal.mock_response_editor(tenant_id,response_id,actor_id,first_revision) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, rc.TenantID, id, current.Principal.ActorID, out.ContentRevision)
		if e != nil {
			return e
		}
		return s.event(ctx, tx, current, out, "EDIT", "DRAFT", "DRAFT", "")
	})
	return out, e
}
func (s *MockResponseService) Submit(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64) (MockResponse, error) {
	return s.transition(ctx, rc, id, expected, "SUBMIT")
}
func (s *MockResponseService) Return(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64) (MockResponse, error) {
	return s.transition(ctx, rc, id, expected, "RETURN")
}
func (s *MockResponseService) Cancel(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64) (MockResponse, error) {
	return s.transition(ctx, rc, id, expected, "CANCEL")
}
func (s *MockResponseService) Approve(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64) (MockResponse, error) {
	return s.transition(ctx, rc, id, expected, "APPROVE")
}

func (s *MockResponseService) transition(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expected int64, action string) (MockResponse, error) {
	var out MockResponse
	if e := s.runtime(); e != nil {
		return out, e
	}
	e := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, e := s.inbox.current(ctx, tx, rc)
		if e != nil {
			return e
		}
		out, e = s.load(ctx, tx, rc.TenantID, id, true)
		if e != nil {
			return e
		}
		permission := PermissionMockResponsePrepare
		if action == "APPROVE" || action == "RETURN" {
			permission = PermissionMockResponseApprove
		}
		if !responseAuthorized(current, out.ProviderOrganizationID, permission) {
			return ErrForbidden
		}
		if e = s.source(ctx, tx, current, out); e != nil {
			return e
		}
		if out.RowVersion != expected {
			return ErrMockResponseVersion
		}
		prior := out.Status
		switch action {
		case "SUBMIT":
			if out.Status != "DRAFT" || out.Decision == "" {
				return ErrMockResponseConflict
			}
			if s.sla != nil {
				if e = s.sla.checkTx(ctx, tx, rc.TenantID, out.InboxID); e != nil {
					return e
				}
			}
			if e = responseMailboxEnabled(ctx, tx, rc.TenantID, out); e != nil {
				return e
			}
			out.Status = "PENDING_APPROVAL"
			out.SubmitterID = &current.Principal.ActorID
			rev := out.ContentRevision
			out.SubmittedRevision = &rev
		case "RETURN":
			if out.Status != "PENDING_APPROVAL" {
				return ErrMockResponseConflict
			}
			out.Status = "DRAFT"
			out.SubmitterID = nil
			out.SubmittedRevision = nil
		case "CANCEL":
			if out.Status != "DRAFT" && out.Status != "PENDING_APPROVAL" {
				return ErrMockResponseConflict
			}
			if current.Principal.ActorID != out.CreatorID {
				return ErrForbidden
			}
			out.Status = "CANCELLED"
			out.SubmitterID = nil
			out.SubmittedRevision = nil
			if s.sla != nil {
				if e = s.sla.closeTx(ctx, tx, rc.TenantID, out.InboxID, "CANCELLED"); e != nil {
					return e
				}
			}
		case "APPROVE":
			if out.Status != "PENDING_APPROVAL" || out.SubmittedRevision == nil || *out.SubmittedRevision != out.ContentRevision {
				return ErrMockResponseConflict
			}
			if s.sla != nil {
				if e = s.sla.checkTx(ctx, tx, rc.TenantID, out.InboxID); e != nil {
					return e
				}
			}
			if e = responseMailboxEnabled(ctx, tx, rc.TenantID, out); e != nil {
				return e
			}
			if current.Principal.ActorID == out.CreatorID || out.SubmitterID != nil && current.Principal.ActorID == *out.SubmitterID {
				return ErrMockResponseSeparation
			}
			var edited bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fiscal.mock_response_editor WHERE tenant_id=$1 AND response_id=$2 AND actor_id=$3)`, rc.TenantID, id, current.Principal.ActorID).Scan(&edited); e != nil {
				return e
			}
			if edited {
				return ErrMockResponseSeparation
			}
			payload, e := json.Marshal(struct {
				Version      int       `json:"version"`
				ResponseID   uuid.UUID `json:"responseId"`
				InboxID      uuid.UUID `json:"inboxId"`
				SourceSHA256 string    `json:"sourceSha256"`
				Decision     string    `json:"decision"`
				ReasonCode   string    `json:"reasonCode,omitempty"`
				ReasonText   string    `json:"reasonText,omitempty"`
			}{1, out.ID, out.InboxID, out.SourceSHA256, out.Decision, out.ReasonCode, out.ReasonText})
			if e != nil {
				return e
			}
			digest := sha256.Sum256(payload)
			out.ApprovedSHA256 = hex.EncodeToString(digest[:])
			out.DeliveryKey = fmt.Sprintf("fiscal.mock.response.%s.%d", out.ID, out.ContentRevision)
			out.CheckerID = &current.Principal.ActorID
			out.Status = "APPROVED"
			_, e = tx.Exec(ctx, `UPDATE fiscal.mock_response SET status='APPROVED',checker_id=$3,approved_payload=$4,approved_sha256=$5,delivery_key=$6,row_version=row_version+1,updated_at=$7 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id, current.Principal.ActorID, payload, digest[:], out.DeliveryKey, s.now())
			if e != nil {
				return e
			}
			if _, _, e = outbox.Publish(ctx, tx, outbox.Event{TenantID: uuid.NullUUID{UUID: rc.TenantID, Valid: true}, AggregateType: "fiscal_mock_response", AggregateID: id, Type: MockResponseOutboxType, Payload: map[string]any{"responseId": id}, DeduplicationKey: out.DeliveryKey}); e != nil {
				return e
			}
		default:
			return ErrInvalid
		}
		if action != "APPROVE" {
			_, e = tx.Exec(ctx, `UPDATE fiscal.mock_response SET status=$3,submitter_id=$4,submitted_revision=$5,row_version=row_version+1,updated_at=$6 WHERE tenant_id=$1 AND id=$2`, rc.TenantID, id, out.Status, out.SubmitterID, out.SubmittedRevision, s.now())
			if e != nil {
				return e
			}
		}
		out.RowVersion++
		out.UpdatedAt = s.now()
		return s.event(ctx, tx, current, out, action, prior, out.Status, "")
	})
	return out, e
}
