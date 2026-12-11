package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/fiscal/validation"
	"github.com/celikbros/kapsora/internal/identity"
)

var ErrValidationBusy = errors.New("fiscal inbox: XML validation already running or busy")

type XMLValidator interface {
	Validate(context.Context, []byte) validation.Result
}

type XMLEvidence struct {
	ID                   uuid.UUID `json:"id"`
	RawSHA256            string    `json:"rawSha256"`
	SchemaManifestSHA256 string    `json:"schemaManifestSha256"`
	SchemaArchiveSHA256  string    `json:"schemaArchiveSha256"`
	EngineVersion        string    `json:"engineVersion"`
	PolicyVersion        string    `json:"policyVersion"`
	XSD                  string    `json:"xsd"`
	Rules                string    `json:"rules"`
	Signature            string    `json:"signature"`
	CheckedBy            uuid.UUID `json:"checkedBy"`
	CheckedAt            time.Time `json:"checkedAt"`
}

type XMLAttempt struct {
	ID        uuid.UUID `json:"id"`
	Outcome   string    `json:"outcome"`
	CheckedAt time.Time `json:"checkedAt"`
}

type XMLValidationView struct {
	Evidence *XMLEvidence `json:"evidence,omitempty"`
	Attempt  *XMLAttempt  `json:"attempt,omitempty"`
	Reused   bool         `json:"reused"`
}

// XMLValidationService keeps source authorization and evidence persistence
// separate from the bounded engine. It never changes inbox trust or money.
// The process-wide instance admits two checks and never queues duplicate work.
type XMLValidationService struct {
	inbox    *Service
	engine   XMLValidator
	mu       sync.Mutex
	inflight map[[2]uuid.UUID]struct{}
}

func NewXMLValidationService(inbox *Service, engine XMLValidator) (*XMLValidationService, error) {
	if inbox == nil {
		return nil, errors.New("fiscal XML validation: inbox required")
	}
	return &XMLValidationService{inbox: inbox, engine: engine, inflight: make(map[[2]uuid.UUID]struct{})}, nil
}

func (s *XMLValidationService) currentItem(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID, mutate bool) (identity.RequestContext, Item, error) {
	current, err := s.inbox.current(ctx, tx, rc)
	if err != nil {
		return current, Item{}, err
	}
	item, err := s.inbox.get(ctx, tx, current, id, false)
	if err != nil {
		return current, Item{}, err
	}
	if mutate && !allowed(current, PermissionImport, item.ProviderOrganizationID) {
		return current, Item{}, ErrForbidden
	}
	var hash string
	if err = tx.QueryRow(ctx, `SELECT encode(sha256,'hex') FROM document.object WHERE tenant_id=$1 AND id=$2`, current.TenantID, item.DocumentID).Scan(&hash); err != nil {
		return current, Item{}, err
	}
	if hash != item.RawSHA256 {
		return current, Item{}, ErrSource
	}
	return current, item, nil
}

func (s *XMLValidationService) evidence(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, item Item) (*XMLEvidence, error) {
	var out XMLEvidence
	err := tx.QueryRow(ctx, `SELECT id,encode(raw_sha256,'hex'),encode(schema_manifest_sha256,'hex'),encode(schema_archive_sha256,'hex'),engine_version,policy_version,xsd_outcome,rules_outcome,signature_outcome,checked_by,checked_at
	 FROM fiscal.xml_validation_evidence WHERE tenant_id=$1 AND inbox_id=$2 AND raw_sha256=decode($3,'hex') AND schema_manifest_sha256=decode($4,'hex') AND engine_version=$5 AND policy_version=$6`,
		tenant, item.ID, item.RawSHA256, validation.SchemaManifestSHA256, validation.EngineVersion, validation.PolicyVersion).Scan(
		&out.ID, &out.RawSHA256, &out.SchemaManifestSHA256, &out.SchemaArchiveSHA256, &out.EngineVersion, &out.PolicyVersion, &out.XSD, &out.Rules, &out.Signature, &out.CheckedBy, &out.CheckedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &out, err
}

func (s *XMLValidationService) Get(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (XMLValidationView, error) {
	var out XMLValidationView
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, err := s.currentItem(ctx, tx, rc, id, false)
		if err != nil {
			return err
		}
		out.Evidence, err = s.evidence(ctx, tx, current.TenantID, item)
		if err == nil && out.Evidence == nil {
			var attempt XMLAttempt
			err = tx.QueryRow(ctx, `SELECT id,outcome,checked_at FROM fiscal.xml_validation_attempt WHERE tenant_id=$1 AND inbox_id=$2 AND raw_sha256=decode($3,'hex') AND schema_manifest_sha256=decode($4,'hex') AND engine_version=$5 AND policy_version=$6 ORDER BY checked_at DESC,id DESC LIMIT 1`, current.TenantID, item.ID, item.RawSHA256, validation.SchemaManifestSHA256, validation.EngineVersion, validation.PolicyVersion).Scan(&attempt.ID, &attempt.Outcome, &attempt.CheckedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				err = nil
			} else if err == nil {
				out.Attempt = &attempt
			}
		}
		return err
	})
	return out, err
}

// CheckStoredAccess is required before any saved POST receipt is disclosed.
// Old permission snapshots and old successful checks never confer access.
func (s *XMLValidationService) CheckStoredAccess(ctx context.Context, rc identity.RequestContext, id uuid.UUID) error {
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		_, _, err := s.currentItem(ctx, tx, rc, id, true)
		return err
	})
}

func (s *XMLValidationService) Check(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (XMLValidationView, error) {
	var out XMLValidationView
	var initial Item
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, err := s.currentItem(ctx, tx, rc, id, true)
		if err != nil {
			return err
		}
		initial = item
		out.Evidence, err = s.evidence(ctx, tx, current.TenantID, item)
		return err
	})
	if err != nil {
		return out, err
	}
	if out.Evidence != nil {
		out.Reused = true
		return out, nil
	}
	key := [2]uuid.UUID{rc.TenantID, id}
	s.mu.Lock()
	_, running := s.inflight[key]
	if running || len(s.inflight) >= 2 {
		s.mu.Unlock()
		return out, ErrValidationBusy
	}
	s.inflight[key] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.inflight, key)
		s.mu.Unlock()
	}()

	// No graph lock or database transaction spans storage I/O or XML work.
	raw, err := s.inbox.source.FiscalSourceOpenBytes(ctx, rc, initial.DocumentID, 2<<20)
	if err != nil {
		return out, ErrSource
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != initial.RawSHA256 {
		return out, ErrSource
	}
	result := validation.Result{XSD: validation.Unavailable}
	if s.engine != nil {
		result = s.engine.Validate(ctx, raw)
		if result.RawSHA256 != initial.RawSHA256 || result.SchemaManifestSHA256 != validation.SchemaManifestSHA256 || result.SchemaArchiveSHA256 != validation.SchemaArchiveSHA256 || result.EngineVersion != validation.EngineVersion || result.PolicyVersion != validation.PolicyVersion || result.Rules != validation.RulesUnavailable || result.Signature != validation.SignatureNotChecked {
			result.XSD = validation.Internal
		}
	}
	completed := result.XSD == validation.Pass || result.XSD == validation.Reject || result.XSD == validation.Unsupported
	if !completed && result.XSD != validation.ResourceLimit && result.XSD != validation.Unavailable {
		result.XSD = validation.Internal
	}
	err = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, err := s.currentItem(ctx, tx, rc, id, true)
		if err != nil {
			return err
		}
		if item.DocumentID != initial.DocumentID || item.RawSHA256 != initial.RawSHA256 {
			return ErrSource
		}
		out.Evidence, err = s.evidence(ctx, tx, current.TenantID, item)
		if err != nil {
			return err
		}
		if out.Evidence != nil {
			out.Reused = true
			return nil
		}
		if !completed {
			attempt := XMLAttempt{Outcome: result.XSD}
			err = tx.QueryRow(ctx, `INSERT INTO fiscal.xml_validation_attempt(tenant_id,inbox_id,raw_sha256,schema_manifest_sha256,engine_version,policy_version,outcome,checked_by) VALUES($1,$2,decode($3,'hex'),decode($4,'hex'),$5,$6,$7,$8) RETURNING id,checked_at`, current.TenantID, item.ID, item.RawSHA256, validation.SchemaManifestSHA256, validation.EngineVersion, validation.PolicyVersion, result.XSD, current.Principal.ActorID).Scan(&attempt.ID, &attempt.CheckedAt)
			out.Attempt = &attempt
			if err != nil {
				return err
			}
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO fiscal.xml_validation_evidence(tenant_id,inbox_id,raw_sha256,schema_manifest_sha256,schema_archive_sha256,engine_version,policy_version,xsd_outcome,checked_by) VALUES($1,$2,decode($3,'hex'),decode($4,'hex'),decode($5,'hex'),$6,$7,$8,$9)`, current.TenantID, item.ID, item.RawSHA256, validation.SchemaManifestSHA256, validation.SchemaArchiveSHA256, validation.EngineVersion, validation.PolicyVersion, result.XSD, current.Principal.ActorID)
			if err != nil {
				return err
			}
			out.Evidence, err = s.evidence(ctx, tx, current.TenantID, item)
			if err != nil {
				return err
			}
		}
		return s.inbox.record(ctx, tx, current, "fiscal.inbox.xml_check", item.ID, map[string]any{"xsd_outcome": result.XSD, "policy_version": validation.PolicyVersion})
	})
	return out, err
}
