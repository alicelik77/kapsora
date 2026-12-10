package provision

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authapp "github.com/celikbros/kapsora/internal/authorization/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
)

func (s *Service) List(ctx context.Context, rc identity.RequestContext, authorizationID uuid.UUID) ([]Artifact, error) {
	if err := s.authority(ctx, rc, authorizationID); err != nil {
		return nil, err
	}
	out := []Artifact{}
	err := s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,authorization_id,request_id,revision,template_version,
            encode(content_sha256,'hex'),document_id,generated_at,generated_by,snapshot
            FROM service.provision_artifact WHERE tenant_id=$1 AND authorization_id=$2 ORDER BY revision DESC`, rc.TenantID, authorizationID)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0)
		for rows.Next() {
			a, err := scanArtifact(rows)
			if err != nil {
				rows.Close()
				return err
			}
			out = append(out, a)
			ids = append(ids, a.ID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(ids) == 0 {
			return nil
		}
		signatures, err := tx.Query(ctx, `SELECT artifact_id,id,recipient_name,collected_at,collected_by,signed_document_id
            FROM service.provision_signature WHERE tenant_id=$1 AND artifact_id=ANY($2::uuid[])`, rc.TenantID, ids)
		if err != nil {
			return err
		}
		defer signatures.Close()
		index := make(map[uuid.UUID]int, len(out))
		for i, a := range out {
			index[a.ID] = i
		}
		for signatures.Next() {
			var artifactID uuid.UUID
			var sig Signature
			if err := signatures.Scan(&artifactID, &sig.ID, &sig.RecipientName, &sig.CollectedAt, &sig.CollectedBy, &sig.SignedDocumentID); err != nil {
				return err
			}
			i, ok := index[artifactID]
			if ok {
				out[i].Signature = &sig
			}
		}
		return signatures.Err()
	})
	return out, err
}

func (s *Service) Get(ctx context.Context, rc identity.RequestContext, authorizationID uuid.UUID, revision int) (Artifact, error) {
	if err := s.authority(ctx, rc, authorizationID); err != nil {
		return Artifact{}, err
	}
	var out Artifact
	err := s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		a, err := scanArtifact(tx.QueryRow(ctx, `SELECT id,authorization_id,request_id,revision,template_version,
            encode(content_sha256,'hex'),document_id,generated_at,generated_by,snapshot
            FROM service.provision_artifact WHERE tenant_id=$1 AND authorization_id=$2 AND revision=$3`,
			rc.TenantID, authorizationID, revision))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var sig Signature
		err = tx.QueryRow(ctx, `SELECT id,recipient_name,collected_at,collected_by,signed_document_id
            FROM service.provision_signature WHERE tenant_id=$1 AND artifact_id=$2`, rc.TenantID, a.ID).
			Scan(&sig.ID, &sig.RecipientName, &sig.CollectedAt, &sig.CollectedBy, &sig.SignedDocumentID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			a.Signature = &sig
		}
		out = a
		return nil
	})
	return out, err
}

// Download records each reprint against the immutable revision. The original PDF is
// read from the document pipeline only after authorization and digest checks.
func (s *Service) Download(ctx context.Context, rc identity.RequestContext, authorizationID uuid.UUID, revision int) (io.ReadCloser, Artifact, error) {
	a, err := s.Get(ctx, rc, authorizationID, revision)
	if err != nil {
		return nil, Artifact{}, err
	}
	digest, err := hex.DecodeString(a.ContentSHA256)
	if err != nil {
		return nil, Artifact{}, err
	}
	body, err := s.Documents.OpenBoundRenderedPDF(ctx, rc.TenantID, a.DocumentID, digest)
	if err != nil {
		return nil, Artifact{}, err
	}
	err = s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO service.provision_access(tenant_id,artifact_id,accessed_by,action)
            VALUES($1,$2,$3,'REPRINT')`, rc.TenantID, a.ID, rc.Principal.ActorID)
		return err
	})
	if err != nil {
		_ = body.Close()
		return nil, Artifact{}, err
	}
	return body, a, nil
}

func (s *Service) RecordSignature(ctx context.Context, rc identity.RequestContext, authorizationID uuid.UUID, revision int,
	recipient string, collectedAt *time.Time, signedDocumentID *uuid.UUID) (Signature, error) {
	if s.RefreshContext == nil && s.RefreshContextTx == nil {
		return Signature{}, identity.ErrPermissionDenied
	}
	if !rc.Has(authapp.PermissionManage) && !rc.Has(PermissionSign) {
		return Signature{}, identity.ErrPermissionDenied
	}
	if _, err := s.writeAuthority(ctx, rc, authorizationID, PermissionSign); err != nil {
		return Signature{}, err
	}
	a, err := s.Get(ctx, rc, authorizationID, revision)
	if err != nil {
		return Signature{}, err
	}
	recipient = strings.TrimSpace(recipient)
	now := s.now()
	collectionTime := now
	if collectedAt != nil {
		collectionTime = *collectedAt
	}
	if recipient == "" || len([]rune(recipient)) > 200 || collectionTime.IsZero() || collectionTime.Before(a.GeneratedAt) || collectionTime.After(now) {
		return Signature{}, ErrSignatureDocument
	}
	var out Signature
	err = s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := documentgraph.Lock(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		if s.RefreshContextTx != nil {
			current, err := s.RefreshContextTx(ctx, tx, rc)
			if err != nil {
				return err
			}
			if current.TenantID != rc.TenantID || current.Principal.ActorID != rc.Principal.ActorID {
				return identity.ErrPermissionDenied
			}
			rc = current
			if !rc.Has(authapp.PermissionManage) && !rc.Has(PermissionSign) {
				return identity.ErrPermissionDenied
			}
		}
		var personID uuid.UUID
		var providerID *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT r.person_id,r.provider_tenant_organization_id
            FROM service.authorization a JOIN service.service_request r ON r.tenant_id=a.tenant_id AND r.id=a.request_id
            WHERE a.tenant_id=$1 AND a.id=$2 AND r.id=$3 FOR UPDATE OF a,r`,
			rc.TenantID, authorizationID, a.RequestID).Scan(&personID, &providerID); err != nil {
			return ErrNotFound
		}
		current, err := s.refreshWriteContext(ctx, tx, rc)
		if err != nil {
			return err
		}
		if current.TenantID != rc.TenantID || (!current.Has(authapp.PermissionManage) && !current.Has(PermissionSign)) {
			return identity.ErrPermissionDenied
		}
		if providerID == nil || !current.CanActForOrganization("health.clinical.read", *providerID) {
			return ErrNotFound
		}
		if bound := current.PersonRestrictionFor("health.clinical.read"); bound != nil && *bound != personID {
			return ErrNotFound
		}
		if providerID != nil && !canActForProvision(current, PermissionSign, *providerID) {
			return ErrNotFound
		}
		if bound := current.PersonRestrictionFor(authapp.PermissionManage, PermissionSign); bound != nil && *bound != personID {
			return ErrNotFound
		}
		if signedDocumentID != nil {
			var clean bool
			err := tx.QueryRow(ctx, `SELECT true FROM document.object d JOIN service.service_request r
                ON r.tenant_id=d.tenant_id AND r.id=$3
				JOIN document.link l ON l.tenant_id=d.tenant_id AND l.object_id=d.id
                WHERE d.tenant_id=$1 AND d.id=$2 AND d.classification='HEALTH' AND d.scan_status='CLEAN' AND d.purged_at IS NULL
                AND d.id<>$4 AND (d.owner_tenant_organization_id=r.provider_tenant_organization_id
                  OR d.owner_person_id=r.person_id)
                AND (d.owner_person_id IS NULL OR d.owner_person_id=r.person_id)
				AND l.aggregate_type='SERVICE_REQUEST' AND l.aggregate_id=r.id
				AND l.document_type_code='SIGNED_PROVISION'
				FOR SHARE OF d,l`, rc.TenantID, *signedDocumentID, a.RequestID, a.DocumentID).Scan(&clean)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrSignatureDocument
			}
			if err != nil {
				return err
			}
			if !clean {
				return ErrSignatureDocument
			}
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO service.provision_signature
            (id,tenant_id,artifact_id,recipient_name,collected_at,collected_by,signed_document_id)
            VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (tenant_id,artifact_id) DO NOTHING`,
			id, rc.TenantID, a.ID, recipient, collectionTime, rc.Principal.ActorID, signedDocumentID)
		if err != nil {
			return err
		}
		var storedID uuid.UUID
		var storedAt time.Time
		err = tx.QueryRow(ctx, `SELECT id,collected_at FROM service.provision_signature WHERE tenant_id=$1 AND artifact_id=$2`, rc.TenantID, a.ID).Scan(&storedID, &storedAt)
		if err != nil {
			return err
		}
		if storedID != id {
			return ErrSignatureExists
		}
		out = Signature{ID: id, RecipientName: recipient, CollectedAt: storedAt, CollectedBy: rc.Principal.ActorID, SignedDocumentID: signedDocumentID}
		return nil
	})
	return out, err
}

// DigestOf is used by receipt generation to compare a saved canonical byte stream.
func DigestOf(body []byte) string { sum := sha256.Sum256(body); return hex.EncodeToString(sum[:]) }
