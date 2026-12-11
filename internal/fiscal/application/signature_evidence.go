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

	"github.com/celikbros/kapsora/internal/fiscal/signature"
	"github.com/celikbros/kapsora/internal/identity"
)

const PermissionSignatureVerify = "fiscal.signature.verify"

var ErrSignatureUnavailable = errors.New("fiscal inbox: synthetic signature evidence unavailable")
var ErrSignatureBusy = errors.New("fiscal inbox: signature check already running or busy")

type SignatureVerifier interface {
	Verify(context.Context, []byte, signature.Policy) signature.Result
}

type SignatureEvidence struct {
	ID                  uuid.UUID `json:"id"`
	RawSHA256           string    `json:"rawSha256"`
	PolicySHA256        string    `json:"policySha256"`
	FixtureKey          string    `json:"fixtureKey"`
	FixtureSHA256       string    `json:"fixtureSha256"`
	RootSHA256          string    `json:"rootSha256"`
	AllowedSignerSHA256 string    `json:"allowedSignerSha256"`
	EngineVersion       string    `json:"engineVersion"`
	PolicyVersion       string    `json:"policyVersion"`
	EvaluationAt        time.Time `json:"evaluationAt"`
	Integrity           string    `json:"integrity"`
	Signer              string    `json:"signer"`
	Revocation          string    `json:"revocation"`
	TrustDomain         string    `json:"trustDomain"`
	SignerSHA256        string    `json:"signerSha256,omitempty"`
	CoveredElement      string    `json:"coveredElement,omitempty"`
	CheckedBy           uuid.UUID `json:"checkedBy"`
	CheckedAt           time.Time `json:"checkedAt"`
}
type SignatureAttempt struct {
	ID        uuid.UUID `json:"id"`
	Outcome   string    `json:"outcome"`
	CheckedAt time.Time `json:"checkedAt"`
}
type SignatureEvidenceView struct {
	Evidence *SignatureEvidence `json:"evidence,omitempty"`
	Attempt  *SignatureAttempt  `json:"attempt,omitempty"`
	Reused   bool               `json:"reused"`
}

// SignatureEvidenceService records isolated synthetic evidence. No result
// changes review status or authorizes a fiscal/financial action.
type SignatureEvidenceService struct {
	inbox    *Service
	engine   SignatureVerifier
	policy   signature.Policy
	info     signature.SyntheticPolicyInfo
	enabled  bool
	mu       sync.Mutex
	inflight map[[2]uuid.UUID]struct{}
}

type selectedSignaturePolicy struct {
	policy        signature.Policy
	info          signature.SyntheticPolicyInfo
	fixtureKey    string
	fixtureSHA256 string
}

func (s *SignatureEvidenceService) selectPolicy(rawSHA256 string) (selectedSignaturePolicy, error) {
	if rawSHA256 == signature.SyntheticSignedInvoiceV2SHA256 {
		p, info, err := signature.SyntheticPolicyV2()
		if err != nil {
			return selectedSignaturePolicy{}, err
		}
		return selectedSignaturePolicy{p, info, signature.SyntheticFixtureKeyV2, signature.SyntheticSignedInvoiceV2SHA256}, nil
	}
	return selectedSignaturePolicy{s.policy, s.info, signature.SyntheticFixtureKey, signature.SyntheticSignedInvoiceSHA256}, nil
}

func NewSignatureEvidenceService(inbox *Service, engine SignatureVerifier, enabled bool) (*SignatureEvidenceService, error) {
	if inbox == nil {
		return nil, errors.New("fiscal signature: inbox required")
	}
	p, info, err := signature.SyntheticPolicy()
	if err != nil {
		return nil, err
	}
	return &SignatureEvidenceService{inbox: inbox, engine: engine, policy: p, info: info, enabled: enabled, inflight: map[[2]uuid.UUID]struct{}{}}, nil
}

func (s *SignatureEvidenceService) Capability() (signature.SyntheticPolicyInfo, bool) {
	if s == nil {
		return signature.SyntheticPolicyInfo{}, false
	}
	return s.info, s.enabled
}

func (s *SignatureEvidenceService) CheckCapabilityAccess(ctx context.Context, rc identity.RequestContext) error {
	if s == nil {
		return ErrSignatureUnavailable
	}
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, err := s.inbox.current(ctx, tx, rc)
		if err != nil {
			return err
		}
		if current.App != identity.AppBackoffice || !current.Has(PermissionRead) || !current.Has(PermissionSignatureVerify) {
			return ErrForbidden
		}
		return nil
	})
}

func (s *SignatureEvidenceService) currentItem(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID, verify bool) (identity.RequestContext, Item, error) {
	current, err := s.inbox.current(ctx, tx, rc)
	if err != nil {
		return current, Item{}, err
	}
	item, err := s.inbox.get(ctx, tx, current, id, false)
	if err != nil {
		return current, Item{}, err
	}
	if current.App != identity.AppBackoffice || (verify && !allowed(current, PermissionSignatureVerify, item.ProviderOrganizationID)) {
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

func (s *SignatureEvidenceService) evidence(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, item Item, selected selectedSignaturePolicy) (*SignatureEvidence, error) {
	var out SignatureEvidence
	var signerHash *string
	err := tx.QueryRow(ctx, `SELECT id,encode(raw_sha256,'hex'),encode(policy_sha256,'hex'),fixture_key,encode(fixture_sha256,'hex'),encode(root_sha256,'hex'),encode(allowed_signer_sha256,'hex'),engine_version,policy_version,evaluation_at,integrity_outcome,signer_outcome,revocation_outcome,trust_domain,encode(signer_sha256,'hex'),covered_element,checked_by,checked_at FROM fiscal.signature_evidence WHERE tenant_id=$1 AND inbox_id=$2 AND raw_sha256=decode($3,'hex') AND policy_sha256=decode($4,'hex') AND engine_version=$5 AND policy_version=$6 AND evaluation_at=$7`, tenant, item.ID, item.RawSHA256, selected.info.PolicySHA256, signature.EngineVersion, selected.info.Version, selected.info.EvaluationTime).Scan(&out.ID, &out.RawSHA256, &out.PolicySHA256, &out.FixtureKey, &out.FixtureSHA256, &out.RootSHA256, &out.AllowedSignerSHA256, &out.EngineVersion, &out.PolicyVersion, &out.EvaluationAt, &out.Integrity, &out.Signer, &out.Revocation, &out.TrustDomain, &signerHash, &out.CoveredElement, &out.CheckedBy, &out.CheckedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if signerHash != nil {
		out.SignerSHA256 = *signerHash
	}
	return &out, nil
}

func (s *SignatureEvidenceService) Get(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (SignatureEvidenceView, error) {
	var out SignatureEvidenceView
	if s == nil || !s.enabled {
		return out, ErrSignatureUnavailable
	}
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, err := s.currentItem(ctx, tx, rc, id, false)
		if err != nil {
			return err
		}
		selected, e := s.selectPolicy(item.RawSHA256)
		if e != nil {
			return e
		}
		out.Evidence, err = s.evidence(ctx, tx, current.TenantID, item, selected)
		if err != nil || out.Evidence != nil {
			return err
		}
		var a SignatureAttempt
		err = tx.QueryRow(ctx, `SELECT id,outcome,checked_at FROM fiscal.signature_attempt WHERE tenant_id=$1 AND inbox_id=$2 AND raw_sha256=decode($3,'hex') AND policy_sha256=decode($4,'hex') AND engine_version=$5 AND policy_version=$6 AND evaluation_at=$7 ORDER BY checked_at DESC,id DESC LIMIT 1`, current.TenantID, item.ID, item.RawSHA256, selected.info.PolicySHA256, signature.EngineVersion, selected.info.Version, selected.info.EvaluationTime).Scan(&a.ID, &a.Outcome, &a.CheckedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err == nil {
			out.Attempt = &a
		}
		return err
	})
	return out, err
}

func (s *SignatureEvidenceService) CheckStoredAccess(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expectedVersion int64) error {
	if s == nil || !s.enabled {
		return ErrSignatureUnavailable
	}
	return s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		_, item, err := s.currentItem(ctx, tx, rc, id, true)
		if err != nil {
			return err
		}
		if item.RowVersion != expectedVersion {
			return ErrVersion
		}
		return nil
	})
}

func (s *SignatureEvidenceService) Check(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expectedVersion int64) (SignatureEvidenceView, error) {
	var out SignatureEvidenceView
	if s == nil || !s.enabled {
		return out, ErrSignatureUnavailable
	}
	var initial Item
	var selected selectedSignaturePolicy
	err := s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, e := s.currentItem(ctx, tx, rc, id, true)
		if e != nil {
			return e
		}
		if item.RowVersion != expectedVersion {
			return ErrVersion
		}
		initial = item
		selected, e = s.selectPolicy(item.RawSHA256)
		if e != nil {
			return e
		}
		out.Evidence, e = s.evidence(ctx, tx, current.TenantID, item, selected)
		return e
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
		return out, ErrSignatureBusy
	}
	s.inflight[key] = struct{}{}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.inflight, key); s.mu.Unlock() }()
	raw, err := s.inbox.source.FiscalSourceOpenBytes(ctx, rc, initial.DocumentID, 2<<20)
	if err != nil {
		return out, ErrSource
	}
	h := sha256.Sum256(raw)
	if hex.EncodeToString(h[:]) != initial.RawSHA256 {
		return out, ErrSource
	}
	result := signature.Result{Integrity: signature.Unavailable, Signer: signature.Unavailable, Revocation: signature.NotChecked, TrustDomain: signature.SyntheticTest}
	if s.engine != nil {
		result = s.engine.Verify(ctx, raw, selected.policy)
	}
	if !validSignatureResult(result, initial.RawSHA256, selected.info) {
		result.Integrity = signature.Unavailable
		result.Signer = signature.Unavailable
	}
	completed := result.Integrity == signature.Pass || result.Integrity == signature.Reject || result.Integrity == signature.Unsupported || result.Integrity == signature.NotChecked
	if completed && result.Signer != signature.Pass && result.Signer != signature.Reject && result.Signer != signature.Unsupported {
		completed = false
		result.Integrity = signature.Unavailable
	}
	attemptCode := result.Integrity
	if attemptCode != signature.ResourceLimit && attemptCode != signature.Unavailable {
		attemptCode = "INTERNAL"
	}
	err = s.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, e := s.currentItem(ctx, tx, rc, id, true)
		if e != nil {
			return e
		}
		if item.DocumentID != initial.DocumentID || item.RawSHA256 != initial.RawSHA256 {
			return ErrSource
		}
		if item.RowVersion != expectedVersion {
			return ErrVersion
		}
		var size int64
		if e = tx.QueryRow(ctx, `SELECT byte_size FROM document.object WHERE tenant_id=$1 AND id=$2`, current.TenantID, item.DocumentID).Scan(&size); e != nil {
			return e
		}
		if size != int64(len(raw)) {
			return ErrSource
		}
		out.Evidence, e = s.evidence(ctx, tx, current.TenantID, item, selected)
		if e != nil {
			return e
		}
		if out.Evidence != nil {
			out.Reused = true
			return nil
		}
		if !completed {
			var a SignatureAttempt
			a.Outcome = attemptCode
			e = tx.QueryRow(ctx, `INSERT INTO fiscal.signature_attempt(tenant_id,inbox_id,raw_sha256,policy_sha256,fixture_key,fixture_sha256,engine_version,policy_version,evaluation_at,outcome,checked_by) VALUES($1,$2,decode($3,'hex'),decode($4,'hex'),$5,decode($6,'hex'),$7,$8,$9,$10,$11) RETURNING id,checked_at`, current.TenantID, item.ID, item.RawSHA256, selected.info.PolicySHA256, selected.fixtureKey, selected.fixtureSHA256, signature.EngineVersion, selected.info.Version, selected.info.EvaluationTime, attemptCode, current.Principal.ActorID).Scan(&a.ID, &a.CheckedAt)
			if e != nil {
				return e
			}
			out.Attempt = &a
		} else {
			var signerHash any
			if result.SignerSHA256 != "" {
				b, decodeErr := hex.DecodeString(result.SignerSHA256)
				if decodeErr != nil {
					return decodeErr
				}
				signerHash = b
			}
			_, e = tx.Exec(ctx, `INSERT INTO fiscal.signature_evidence(tenant_id,inbox_id,raw_sha256,policy_sha256,fixture_key,fixture_sha256,root_sha256,allowed_signer_sha256,engine_version,policy_version,evaluation_at,integrity_outcome,signer_outcome,signer_sha256,covered_element,checked_by) VALUES($1,$2,decode($3,'hex'),decode($4,'hex'),$5,decode($6,'hex'),decode($7,'hex'),decode($8,'hex'),$9,$10,$11,$12,$13,$14,$15,$16)`, current.TenantID, item.ID, item.RawSHA256, selected.info.PolicySHA256, selected.fixtureKey, selected.fixtureSHA256, selected.info.RootSHA256, selected.info.AllowedSignerSHA256, signature.EngineVersion, selected.info.Version, selected.info.EvaluationTime, result.Integrity, result.Signer, signerHash, result.CoveredElement, current.Principal.ActorID)
			if e != nil {
				return e
			}
			out.Evidence, e = s.evidence(ctx, tx, current.TenantID, item, selected)
			if e != nil {
				return e
			}
		}
		return s.inbox.record(ctx, tx, current, "fiscal.inbox.signature_check", item.ID, map[string]any{"integrity": result.Integrity, "signer": result.Signer, "policy_version": selected.info.Version})
	})
	return out, err
}

func validSignatureResult(r signature.Result, rawHash string, info signature.SyntheticPolicyInfo) bool {
	if r.RawSHA256 != rawHash || r.EngineVersion != signature.EngineVersion || r.PolicyVersion != signature.PolicyVersion || r.Revocation != signature.NotChecked || r.TrustDomain != signature.SyntheticTest {
		return false
	}
	if r.SignerSHA256 != "" {
		b, e := hex.DecodeString(r.SignerSHA256)
		if e != nil || len(b) != 32 {
			return false
		}
	}
	if r.Integrity == signature.Pass && (r.Signer != signature.Pass || r.CoveredElement != "{urn:oasis:names:specification:ubl:schema:xsd:Invoice-2}Invoice" || r.SignerSHA256 != info.AllowedSignerSHA256) {
		return false
	}
	return true
}
