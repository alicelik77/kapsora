package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/fiscal/revocation"
	"github.com/celikbros/kapsora/internal/fiscal/signature"
	"github.com/celikbros/kapsora/internal/identity"
)

var ErrRevocationUnavailable = errors.New("fiscal inbox: synthetic CRL evidence unavailable")
var ErrRevocationSignature = errors.New("fiscal inbox: successful current signature evidence required")
var ErrRevocationUnsupported = errors.New("fiscal inbox: supplied CRL unsupported")
var ErrRevocationExpired = errors.New("fiscal inbox: supplied CRL outside evaluation time")
var ErrRevocationMalformed = errors.New("fiscal inbox: supplied CRL malformed")
var ErrRevocationMismatch = errors.New("fiscal inbox: supplied CRL issuer mismatch")
var ErrRevocationLimit = errors.New("fiscal inbox: supplied CRL too large")

// Base64 JSON must also fit the existing one MiB idempotency request bound.
const MaxCRLEvidenceBytes = 700 << 10

type RevocationEvidence struct {
	ID                  uuid.UUID `json:"id"`
	SignatureEvidenceID uuid.UUID `json:"signatureEvidenceId"`
	RawSHA256           string    `json:"rawSha256"`
	PolicySHA256        string    `json:"policySha256"`
	IssuerSHA256        string    `json:"issuerSha256"`
	LeafSHA256          string    `json:"leafSha256"`
	CRLSHA256           string    `json:"crlSha256"`
	EngineVersion       string    `json:"engineVersion"`
	PolicyVersion       string    `json:"policyVersion"`
	EvaluationAt        time.Time `json:"evaluationAt"`
	ThisUpdate          time.Time `json:"thisUpdate"`
	NextUpdate          time.Time `json:"nextUpdate"`
	Outcome             string    `json:"outcome"`
	CheckedBy           uuid.UUID `json:"checkedBy"`
	CheckedAt           time.Time `json:"checkedAt"`
}

type RevocationEvidenceView struct {
	Evidence   []RevocationEvidence `json:"evidence"`
	NextCursor string               `json:"nextCursor,omitempty"`
}
type RevocationCheckView struct {
	Evidence RevocationEvidence `json:"evidence"`
	Reused   bool               `json:"reused"`
}

// RevocationEvidenceService adds a separate observation to a successful v2
// signature result. The caller never chooses issuer, leaf or evaluation time.
type RevocationEvidenceService struct{ signatures *SignatureEvidenceService }

func NewRevocationEvidenceService(signatures *SignatureEvidenceService) *RevocationEvidenceService {
	return &RevocationEvidenceService{signatures: signatures}
}

func (s *RevocationEvidenceService) available() bool {
	return s != nil && s.signatures != nil && s.signatures.enabled
}

func (s *RevocationEvidenceService) current(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, id uuid.UUID, verify bool) (identity.RequestContext, Item, signature.SyntheticPolicyInfo, error) {
	var empty signature.SyntheticPolicyInfo
	if !s.available() {
		return rc, Item{}, empty, ErrRevocationUnavailable
	}
	current, item, err := s.signatures.currentItem(ctx, tx, rc, id, verify)
	if err != nil {
		return current, item, empty, err
	}
	_, info, err := signature.SyntheticPolicyV2()
	if err != nil {
		return current, item, empty, ErrRevocationUnavailable
	}
	if item.RawSHA256 != signature.SyntheticSignedInvoiceV2SHA256 {
		return current, item, empty, ErrRevocationUnavailable
	}
	return current, item, info, nil
}

func (s *RevocationEvidenceService) Get(ctx context.Context, rc identity.RequestContext, id uuid.UUID, cursor uuid.UUID) (RevocationEvidenceView, error) {
	out := RevocationEvidenceView{Evidence: []RevocationEvidence{}}
	if !s.available() {
		return out, ErrRevocationUnavailable
	}
	err := s.signatures.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, info, err := s.current(ctx, tx, rc, id, false)
		if err != nil {
			return err
		}
		var beforeTime *time.Time
		if cursor != uuid.Nil {
			var t time.Time
			e := tx.QueryRow(ctx, `SELECT checked_at FROM fiscal.revocation_evidence WHERE tenant_id=$1 AND inbox_id=$2 AND raw_sha256=decode($3,'hex') AND policy_sha256=decode($4,'hex') AND issuer_sha256=decode($5,'hex') AND leaf_sha256=decode($6,'hex') AND policy_version=$7 AND engine_version=$8 AND evaluation_at=$9 AND id=$10`, current.TenantID, item.ID, item.RawSHA256, info.PolicySHA256, info.RootSHA256, info.AllowedSignerSHA256, info.Version, revocation.EngineVersion, info.EvaluationTime, cursor).Scan(&t)
			if errors.Is(e, pgx.ErrNoRows) {
				return ErrInvalid
			}
			if e != nil {
				return e
			}
			beforeTime = &t
		}
		rows, err := tx.Query(ctx, `SELECT id,signature_evidence_id,encode(raw_sha256,'hex'),encode(policy_sha256,'hex'),encode(issuer_sha256,'hex'),encode(leaf_sha256,'hex'),encode(crl_sha256,'hex'),engine_version,policy_version,evaluation_at,this_update,next_update,outcome,checked_by,checked_at FROM fiscal.revocation_evidence WHERE tenant_id=$1 AND inbox_id=$2 AND raw_sha256=decode($3,'hex') AND policy_sha256=decode($4,'hex') AND issuer_sha256=decode($5,'hex') AND leaf_sha256=decode($6,'hex') AND policy_version=$7 AND engine_version=$8 AND evaluation_at=$9 AND ($10::timestamptz IS NULL OR (checked_at,id)<($10,$11)) ORDER BY checked_at DESC,id DESC LIMIT 51`, current.TenantID, item.ID, item.RawSHA256, info.PolicySHA256, info.RootSHA256, info.AllowedSignerSHA256, info.Version, revocation.EngineVersion, info.EvaluationTime, beforeTime, cursor)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e RevocationEvidence
			if err := rows.Scan(&e.ID, &e.SignatureEvidenceID, &e.RawSHA256, &e.PolicySHA256, &e.IssuerSHA256, &e.LeafSHA256, &e.CRLSHA256, &e.EngineVersion, &e.PolicyVersion, &e.EvaluationAt, &e.ThisUpdate, &e.NextUpdate, &e.Outcome, &e.CheckedBy, &e.CheckedAt); err != nil {
				return err
			}
			if len(out.Evidence) == 50 {
				out.NextCursor = out.Evidence[49].ID.String()
				break
			}
			out.Evidence = append(out.Evidence, e)
		}
		return rows.Err()
	})
	return out, err
}

func (s *RevocationEvidenceService) CheckStoredAccess(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expectedVersion int64) error {
	if !s.available() {
		return ErrRevocationUnavailable
	}
	return s.signatures.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		_, item, _, err := s.current(ctx, tx, rc, id, true)
		if err != nil {
			return err
		}
		if item.RowVersion != expectedVersion {
			return ErrVersion
		}
		return nil
	})
}

func (s *RevocationEvidenceService) Check(ctx context.Context, rc identity.RequestContext, id uuid.UUID, expectedVersion int64, signatureID uuid.UUID, crl []byte) (RevocationCheckView, error) {
	var out RevocationCheckView
	if !s.available() {
		return out, ErrRevocationUnavailable
	}
	if signatureID == uuid.Nil {
		return out, ErrRevocationSignature
	}
	if len(crl) == 0 {
		return out, ErrRevocationMalformed
	}
	if len(crl) > MaxCRLEvidenceBytes {
		return out, ErrRevocationLimit
	}
	var initial Item
	var info signature.SyntheticPolicyInfo
	err := s.signatures.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, selected, e := s.current(ctx, tx, rc, id, true)
		if e != nil {
			return e
		}
		if item.RowVersion != expectedVersion {
			return ErrVersion
		}
		if e = validRevocationSignature(ctx, tx, current.TenantID, item, signatureID, selected); e != nil {
			return e
		}
		initial, info = item, selected
		return nil
	})
	if err != nil {
		return out, err
	}
	raw, err := s.signatures.inbox.source.FiscalSourceOpenBytes(ctx, rc, initial.DocumentID, 2<<20)
	if err != nil {
		return out, ErrSource
	}
	rawSum := sha256.Sum256(raw)
	if hex.EncodeToString(rawSum[:]) != initial.RawSHA256 {
		return out, ErrSource
	}
	policy, _, err := signature.SyntheticPolicyV2()
	if err != nil {
		return out, ErrRevocationUnavailable
	}
	result := revocation.Check(ctx, revocation.Input{IssuerDER: policy.Roots[0].Raw, LeafDER: signature.SyntheticLeafV2DER(), CRLDER: crl, EvaluationTime: info.EvaluationTime})
	if result.Outcome != revocation.Good && result.Outcome != revocation.Revoked {
		return out, revocationError(result.Reason)
	}
	issuerHash := sha256.Sum256(policy.Roots[0].Raw)
	leafDER := signature.SyntheticLeafV2DER()
	leafHash := sha256.Sum256(leafDER)
	crlHash := sha256.Sum256(crl)
	if result.EngineVersion != revocation.EngineVersion || result.IssuerSHA256 != hex.EncodeToString(issuerHash[:]) || result.LeafSHA256 != hex.EncodeToString(leafHash[:]) || result.CRLSHA256 != hex.EncodeToString(crlHash[:]) || !result.EvaluationTime.Equal(info.EvaluationTime) || !result.NextUpdate.After(result.ThisUpdate) {
		return out, ErrRevocationUnavailable
	}
	err = s.signatures.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
		current, item, selected, e := s.current(ctx, tx, rc, id, true)
		if e != nil {
			return e
		}
		if item.DocumentID != initial.DocumentID || item.RawSHA256 != initial.RawSHA256 {
			return ErrSource
		}
		if item.RowVersion != expectedVersion {
			return ErrVersion
		}
		if selected.PolicySHA256 != info.PolicySHA256 {
			return ErrRevocationUnavailable
		}
		if e = validRevocationSignature(ctx, tx, current.TenantID, item, signatureID, info); e != nil {
			return e
		}
		var size int64
		if e = tx.QueryRow(ctx, `SELECT byte_size FROM document.object WHERE tenant_id=$1 AND id=$2`, current.TenantID, item.DocumentID).Scan(&size); e != nil {
			return e
		}
		if size != int64(len(raw)) {
			return ErrSource
		}
		out.Evidence, e = selectRevocationEvidence(ctx, tx, current.TenantID, item.ID, signatureID, item.RawSHA256, info, result)
		if e != nil {
			return e
		}
		if out.Evidence.ID != uuid.Nil {
			out.Reused = true
			return nil
		}
		e = tx.QueryRow(ctx, `INSERT INTO fiscal.revocation_evidence(tenant_id,inbox_id,signature_evidence_id,raw_sha256,policy_sha256,issuer_sha256,leaf_sha256,crl_sha256,crl_der,engine_version,policy_version,evaluation_at,this_update,next_update,outcome,checked_by) VALUES($1,$2,$3,decode($4,'hex'),decode($5,'hex'),decode($6,'hex'),decode($7,'hex'),decode($8,'hex'),$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`, current.TenantID, item.ID, signatureID, item.RawSHA256, info.PolicySHA256, result.IssuerSHA256, result.LeafSHA256, result.CRLSHA256, crl, result.EngineVersion, info.Version, info.EvaluationTime, result.ThisUpdate, result.NextUpdate, result.Outcome, current.Principal.ActorID).Scan(&out.Evidence.ID)
		if e != nil {
			return e
		}
		out.Evidence, e = selectRevocationEvidence(ctx, tx, current.TenantID, item.ID, signatureID, item.RawSHA256, info, result)
		if e != nil {
			return e
		}
		return s.signatures.inbox.record(ctx, tx, current, "fiscal.inbox.revocation_check", item.ID, map[string]any{"outcome": result.Outcome, "policy_version": info.Version})
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		// Concurrent identical submissions converge on the same immutable row.
		e := s.signatures.inbox.transaction(ctx, rc, func(tx pgx.Tx) error {
			current, item, selected, inner := s.current(ctx, tx, rc, id, true)
			if inner != nil {
				return inner
			}
			if item.RowVersion != expectedVersion {
				return ErrVersion
			}
			if inner = validRevocationSignature(ctx, tx, current.TenantID, item, signatureID, selected); inner != nil {
				return inner
			}
			out.Evidence, inner = selectRevocationEvidence(ctx, tx, current.TenantID, item.ID, signatureID, item.RawSHA256, selected, result)
			if inner == nil && out.Evidence.ID == uuid.Nil {
				return ErrRevocationUnavailable
			}
			out.Reused = true
			return inner
		})
		return out, e
	}
	return out, err
}

func validRevocationSignature(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, item Item, id uuid.UUID, info signature.SyntheticPolicyInfo) error {
	var count int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal.signature_evidence WHERE tenant_id=$1 AND inbox_id=$2 AND id=$3 AND raw_sha256=decode($4,'hex') AND policy_sha256=decode($5,'hex') AND fixture_key=$6 AND fixture_sha256=decode($7,'hex') AND root_sha256=decode($8,'hex') AND allowed_signer_sha256=decode($9,'hex') AND signer_sha256=allowed_signer_sha256 AND engine_version=$10 AND policy_version=$11 AND evaluation_at=$12 AND integrity_outcome='PASS' AND signer_outcome='PASS'`, tenant, item.ID, id, item.RawSHA256, info.PolicySHA256, signature.SyntheticFixtureKeyV2, signature.SyntheticSignedInvoiceV2SHA256, info.RootSHA256, info.AllowedSignerSHA256, signature.EngineVersion, info.Version, info.EvaluationTime).Scan(&count)
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrRevocationSignature
	}
	return nil
}

func selectRevocationEvidence(ctx context.Context, tx pgx.Tx, tenant, inbox, signatureID uuid.UUID, rawHash string, info signature.SyntheticPolicyInfo, result revocation.Evidence) (RevocationEvidence, error) {
	var e RevocationEvidence
	err := tx.QueryRow(ctx, `SELECT id,signature_evidence_id,encode(raw_sha256,'hex'),encode(policy_sha256,'hex'),encode(issuer_sha256,'hex'),encode(leaf_sha256,'hex'),encode(crl_sha256,'hex'),engine_version,policy_version,evaluation_at,this_update,next_update,outcome,checked_by,checked_at FROM fiscal.revocation_evidence WHERE tenant_id=$1 AND inbox_id=$2 AND signature_evidence_id=$3 AND raw_sha256=decode($4,'hex') AND policy_sha256=decode($5,'hex') AND issuer_sha256=decode($6,'hex') AND leaf_sha256=decode($7,'hex') AND crl_sha256=decode($8,'hex') AND engine_version=$9 AND policy_version=$10 AND evaluation_at=$11`, tenant, inbox, signatureID, rawHash, info.PolicySHA256, result.IssuerSHA256, result.LeafSHA256, result.CRLSHA256, revocation.EngineVersion, info.Version, info.EvaluationTime).Scan(&e.ID, &e.SignatureEvidenceID, &e.RawSHA256, &e.PolicySHA256, &e.IssuerSHA256, &e.LeafSHA256, &e.CRLSHA256, &e.EngineVersion, &e.PolicyVersion, &e.EvaluationAt, &e.ThisUpdate, &e.NextUpdate, &e.Outcome, &e.CheckedBy, &e.CheckedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return RevocationEvidence{}, nil
	}
	if err == nil && (e.Outcome != result.Outcome || !e.ThisUpdate.Equal(result.ThisUpdate) || !e.NextUpdate.Equal(result.NextUpdate) || e.EngineVersion != revocation.EngineVersion || e.PolicyVersion != info.Version || !e.EvaluationAt.Equal(info.EvaluationTime) || e.IssuerSHA256 != result.IssuerSHA256 || e.LeafSHA256 != result.LeafSHA256) {
		return RevocationEvidence{}, ErrRevocationUnavailable
	}
	return e, err
}

func revocationError(reason string) error {
	switch reason {
	case "INPUT_LIMIT", "ENTRY_LIMIT":
		return ErrRevocationLimit
	case "CRL_TIME_INVALID", "CERTIFICATE_TIME_INVALID":
		return ErrRevocationExpired
	case "CRL_ISSUER_MISMATCH", "LEAF_ISSUER_MISMATCH", "CRL_SIGNATURE_INVALID", "ISSUER_NOT_AUTHORIZED":
		return ErrRevocationMismatch
	case "ISSUER_NOT_VALID_AT_CRL_ISSUANCE":
		return ErrRevocationExpired
	case "UNSUPPORTED_CRL_SCOPE_OR_EXTENSION", "CERTIFICATE_EXTENSION_UNSUPPORTED", "KEY_UNSUPPORTED", "CRL_REASON_UNSUPPORTED":
		return ErrRevocationUnsupported
	case "CRL_MALFORMED", "CRL_ENTRY_INVALID", "CRL_ENTRY_DUPLICATE":
		return ErrRevocationMalformed
	default:
		return ErrRevocationUnavailable
	}
}
