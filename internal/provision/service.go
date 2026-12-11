package provision

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	authapp "github.com/celikbros/kapsora/internal/authorization/application"
	docapp "github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/document/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/documentgraph"
)

var (
	ErrNotFound          = errors.New("provision: artifact or authorization not found")
	ErrStale             = errors.New("provision: stale authorization version")
	ErrDischargeRequired = errors.New("provision: inpatient discharge required")
	ErrSignatureDocument = errors.New("provision: signed document must be clean and owned")
	ErrSignatureExists   = errors.New("provision: signature already recorded")
)

const (
	PermissionGenerate = "provision.generate"
	PermissionSign     = "provision.sign"
)

type AuthorizationReader interface {
	Get(context.Context, identity.RequestContext, uuid.UUID) (authapp.AuthorizationView, error)
	GetForProvision(context.Context, identity.RequestContext, uuid.UUID, string) (authapp.AuthorizationView, error)
}
type Documents interface {
	StoreRendered(context.Context, uuid.UUID, docapp.RenderedFile) (docapp.Document, error)
	OpenBoundRenderedPDF(context.Context, uuid.UUID, uuid.UUID, []byte) (io.ReadCloser, error)
}
type Service struct {
	Pool          *pgxpool.Pool
	Authorization AuthorizationReader
	Documents     Documents
	Now           func() time.Time
	// RefreshContext reloads current grants after the source row lock. API writes
	// refuse to run without it, so a revoked scope cannot finish a pending form.
	RefreshContext    func(context.Context, identity.RequestContext) (identity.RequestContext, error)
	RefreshContextTx  func(context.Context, pgx.Tx, identity.RequestContext) (identity.RequestContext, error)
	TemplateAuthority interface {
		CheckTx(context.Context, pgx.Tx, identity.RequestContext, bool) error
	}
}

type Artifact struct {
	ID              uuid.UUID  `json:"id"`
	AuthorizationID uuid.UUID  `json:"authorizationId"`
	RequestID       uuid.UUID  `json:"requestId"`
	Revision        int        `json:"revision"`
	TemplateVersion int        `json:"templateVersion"`
	ContentSHA256   string     `json:"contentSha256"`
	DocumentID      uuid.UUID  `json:"documentId"`
	GeneratedAt     time.Time  `json:"generatedAt"`
	GeneratedBy     *uuid.UUID `json:"generatedBy,omitempty"`
	Snapshot        Snapshot   `json:"snapshot"`
	Signature       *Signature `json:"signature,omitempty"`
}
type Signature struct {
	ID               uuid.UUID  `json:"id"`
	RecipientName    string     `json:"recipientName"`
	CollectedAt      time.Time  `json:"collectedAt"`
	CollectedBy      uuid.UUID  `json:"collectedBy"`
	SignedDocumentID *uuid.UUID `json:"signedDocumentId,omitempty"`
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
func (s *Service) refreshWriteContext(ctx context.Context, tx pgx.Tx, rc identity.RequestContext) (identity.RequestContext, error) {
	if s.RefreshContextTx != nil {
		return s.RefreshContextTx(ctx, tx, rc)
	}
	return s.RefreshContext(ctx, rc)
}
func (s *Service) tx(ctx context.Context, rc identity.RequestContext, f func(context.Context, pgx.Tx) error) error {
	return db.WithTenantTx(ctx, s.Pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, f)
}

// authority delegates the row-level access decision to the existing authorization
// service, then verifies its linked request under the generation transaction.
func (s *Service) authority(ctx context.Context, rc identity.RequestContext, id uuid.UUID) error {
	v, err := s.Authorization.Get(ctx, rc, id)
	if err != nil {
		return ErrNotFound
	}
	return s.clinicalSource(ctx, rc, v.Authorization.RequestID)
}

func (s *Service) writeAuthority(ctx context.Context, rc identity.RequestContext, id uuid.UUID, permission string) (authapp.AuthorizationView, error) {
	v, err := s.Authorization.GetForProvision(ctx, rc, id, permission)
	if err != nil {
		return v, ErrNotFound
	}
	if err := s.clinicalSource(ctx, rc, v.Authorization.RequestID); err != nil {
		return authapp.AuthorizationView{}, err
	}
	return v, nil
}

func (s *Service) clinicalSource(ctx context.Context, rc identity.RequestContext, requestID uuid.UUID) error {
	return s.tx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		var person uuid.UUID
		var provider *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT person_id,provider_tenant_organization_id FROM service.service_request
            WHERE tenant_id=$1 AND id=$2`, rc.TenantID, requestID).Scan(&person, &provider)
		if err != nil {
			return ErrNotFound
		}
		if provider == nil || !rc.CanActForOrganization("health.clinical.read", *provider) {
			return ErrNotFound
		}
		if bound := rc.PersonRestrictionFor("health.clinical.read"); bound != nil && *bound != person {
			return ErrNotFound
		}
		return nil
	})
}

// CheckCommandAuthority lets a stored idempotency receipt recheck the current
// operation grant and source scope before returning any saved response bytes.
func (s *Service) CheckCommandAuthority(ctx context.Context, rc identity.RequestContext, id uuid.UUID, permission string) error {
	if permission != PermissionGenerate && permission != PermissionSign {
		return identity.ErrPermissionDenied
	}
	if !rc.Has(authapp.PermissionManage) && !rc.Has(permission) {
		return identity.ErrPermissionDenied
	}
	_, err := s.writeAuthority(ctx, rc, id, permission)
	return err
}

func (s *Service) Generate(ctx context.Context, rc identity.RequestContext, authorizationID uuid.UUID, expected int64) (Artifact, error) {
	if s.RefreshContext == nil && s.RefreshContextTx == nil {
		return Artifact{}, identity.ErrPermissionDenied
	}
	if !rc.Has(authapp.PermissionManage) && !rc.Has(PermissionGenerate) {
		return Artifact{}, identity.ErrPermissionDenied
	}
	authority, err := s.writeAuthority(ctx, rc, authorizationID, PermissionGenerate)
	if err != nil {
		return Artifact{}, err
	}
	if authority.Authorization.RowVersion != expected {
		return Artifact{}, ErrStale
	}
	var out Artifact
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
			if !rc.Has(authapp.PermissionManage) && !rc.Has(PermissionGenerate) {
				return identity.ErrPermissionDenied
			}
		}
		var requestID, personID, programID uuid.UUID
		var providerID *uuid.UUID
		var authRef, requestRef, status string
		var serviceDate time.Time
		var authVersion int64
		var requestVersion int
		err := tx.QueryRow(ctx, `SELECT a.request_id, a.authorization_reference, a.status, a.row_version,
            r.request_reference, r.person_id, r.provider_tenant_organization_id, r.program_id,
            r.service_date, r.current_version_no
            FROM service.authorization a JOIN service.service_request r ON r.tenant_id=a.tenant_id AND r.id=a.request_id
            WHERE a.tenant_id=$1 AND a.id=$2 FOR UPDATE OF a, r`, rc.TenantID, authorizationID).
			Scan(&requestID, &authRef, &status, &authVersion, &requestRef, &personID, &providerID, &programID, &serviceDate, &requestVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if requestID != authority.Authorization.RequestID || authVersion != expected {
			return ErrStale
		}
		current, err := s.refreshWriteContext(ctx, tx, rc)
		if err != nil {
			return err
		}
		if current.TenantID != rc.TenantID || (!current.Has(authapp.PermissionManage) && !current.Has(PermissionGenerate)) {
			return identity.ErrPermissionDenied
		}
		if providerID == nil || !current.CanActForOrganization("health.clinical.read", *providerID) {
			return ErrNotFound
		}
		if bound := current.PersonRestrictionFor("health.clinical.read"); bound != nil && *bound != personID {
			return ErrNotFound
		}
		if providerID != nil && !canActForProvision(current, PermissionGenerate, *providerID) {
			return ErrNotFound
		}
		if bound := current.PersonRestrictionFor(authapp.PermissionManage, PermissionGenerate); bound != nil && *bound != personID {
			return ErrNotFound
		}
		var personName string
		if err := tx.QueryRow(ctx, `SELECT concat_ws(' ',first_name,middle_name,last_name)
            FROM party.person WHERE tenant_id=$1 AND id=$2`, rc.TenantID, personID).Scan(&personName); err != nil {
			return err
		}
		providerName := ""
		if providerID != nil {
			if err := tx.QueryRow(ctx, `SELECT o.display_name FROM directory.tenant_organization t
                JOIN directory.organization o ON o.id=t.organization_id WHERE t.tenant_id=$1 AND t.id=$2`,
				rc.TenantID, *providerID).Scan(&providerName); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT d.name FROM service.service_request_version v
            JOIN service.service_request_item i ON i.tenant_id=v.tenant_id AND i.service_request_version_id=v.id
            JOIN catalog.service_definition d ON d.tenant_id=i.tenant_id AND d.id=i.service_definition_id
            WHERE v.tenant_id=$1 AND v.service_request_id=$2 AND v.version_no=$3
              AND i.status IN ('APPROVED','PARTIALLY_APPROVED') ORDER BY i.line_no`, rc.TenantID, requestID, requestVersion)
		if err != nil {
			return err
		}
		serviceNames := []string{}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return err
			}
			serviceNames = append(serviceNames, name)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		templateVersion := TemplateVersion
		requireDischarge := true
		var templatePolicyID uuid.UUID
		var templateSourceRef, templateEffectiveFrom string
		var configuredVersion *int
		var configuredDischarge *bool
		err = tx.QueryRow(ctx, `SELECT id,version,requires_discharge,source_ref,effective_from::text FROM service.provision_template_policy
			WHERE tenant_id=$1 AND program_id=$2 AND status='ACTIVE' AND effective_from<=$3::date
			ORDER BY effective_from DESC,version DESC LIMIT 1`, rc.TenantID, programID, serviceDate).
			Scan(&templatePolicyID, &templateVersion, &requireDischarge, &templateSourceRef, &templateEffectiveFrom)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if templatePolicyID == uuid.Nil {
			err = tx.QueryRow(ctx, `SELECT version, requires_discharge FROM service.provision_template
            WHERE tenant_id=$1 AND program_id=$2 AND active ORDER BY version DESC LIMIT 1`, rc.TenantID, programID).
				Scan(&configuredVersion, &configuredDischarge)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if configuredVersion != nil {
				templateVersion = *configuredVersion
				requireDischarge = *configuredDischarge
			}
		}

		var caseID *uuid.UUID
		var admissionAt, dischargeAt *time.Time
		var stayVersion *int64
		err = tx.QueryRow(ctx, `SELECT case_id, admission_at, discharge_at, row_version FROM health.inpatient_stay
            WHERE tenant_id=$1 AND authorization_id=$2 ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, rc.TenantID, authorizationID).
			Scan(&caseID, &admissionAt, &dischargeAt, &stayVersion)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if caseID != nil && requireDischarge && dischargeAt == nil {
			return ErrDischargeRequired
		}

		var last Artifact
		policyIdentity := ""
		if templatePolicyID != uuid.Nil {
			policyIdentity = templatePolicyID.String()
		}
		last, err = scanArtifact(tx.QueryRow(ctx, `SELECT id, authorization_id, request_id, revision, template_version,
            encode(content_sha256,'hex'), document_id, generated_at, generated_by, snapshot
            FROM service.provision_artifact WHERE tenant_id=$1 AND authorization_id=$2
            ORDER BY revision DESC LIMIT 1`, rc.TenantID, authorizationID))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && last.Snapshot.SourceAuthorizationVersion == authVersion &&
			last.Snapshot.SourceRequestVersion == requestVersion && last.Snapshot.SourceStayVersion == derefInt64(stayVersion) &&
			last.TemplateVersion == templateVersion && last.Snapshot.TemplatePolicyID == policyIdentity {
			out = last
			return nil
		}

		revision := 1
		if last.ID != uuid.Nil {
			revision = last.Revision + 1
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		snapshot := Snapshot{ArtifactID: id.String(), Revision: revision, RequestID: requestID.String(),
			RequestReference: requestRef, AuthorizationID: authorizationID.String(), AuthorizationReference: authRef,
			PersonID: personID.String(), PersonName: personName, ProviderName: providerName, ServiceNames: serviceNames, TimeZone: rc.TimeZone,
			ServiceDate: serviceDate.Format("2006-01-02"), AuthorizationStatus: status,
			GeneratedAt: s.now(), TemplateVersion: templateVersion, SourceAuthorizationVersion: authVersion,
			SourceRequestVersion: requestVersion, SourceStayVersion: derefInt64(stayVersion)}
		if templatePolicyID != uuid.Nil {
			snapshot.TemplatePolicyID = templatePolicyID.String()
			snapshot.TemplateSourceRef = templateSourceRef
			snapshot.TemplateEffectiveFrom = templateEffectiveFrom
		}
		if providerID != nil {
			snapshot.ProviderOrganizationID = providerID.String()
		}
		if caseID != nil {
			snapshot.CaseID = caseID.String()
		}
		if admissionAt != nil {
			snapshot.AdmissionAt = admissionAt.UTC().Format(time.RFC3339)
		}
		if dischargeAt != nil {
			snapshot.DischargeAt = dischargeAt.UTC().Format(time.RFC3339)
		}
		pdf, err := RenderPDF(snapshot)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(pdf)
		doc, err := s.Documents.StoreRendered(ctx, rc.TenantID, docapp.RenderedFile{
			Filename: fmt.Sprintf("provizyon-%s-r%d.pdf", authorizationID, revision), ContentType: "application/pdf",
			Classification: domain.ClassHealth, Body: pdf, OwnerOrganizationID: providerID,
			Detail: map[string]any{"artifact_id": id.String(), "authorization_id": authorizationID.String(), "revision": revision},
			Action: "provision.render.store",
		})
		if err != nil {
			return err
		}
		raw, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO service.provision_artifact
            (id,tenant_id,authorization_id,request_id,revision,template_version,source_authorization_version,
             source_request_version,source_stay_version,snapshot,content_sha256,document_id,generated_at,generated_by)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
			id, rc.TenantID, authorizationID, requestID, revision, templateVersion, authVersion, requestVersion,
			stayVersion, raw, digest[:], doc.Object.ID, snapshot.GeneratedAt, rc.Principal.ActorID)
		if err != nil {
			return err
		}
		out = Artifact{ID: id, AuthorizationID: authorizationID, RequestID: requestID, Revision: revision,
			TemplateVersion: templateVersion, ContentSHA256: fmt.Sprintf("%x", digest), DocumentID: doc.Object.ID,
			GeneratedAt: snapshot.GeneratedAt, GeneratedBy: &rc.Principal.ActorID, Snapshot: snapshot}
		return nil
	})
	return out, err
}

func derefInt64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
func canActForProvision(rc identity.RequestContext, permission string, organizationID uuid.UUID) bool {
	return rc.CanActForOrganization(authapp.PermissionManage, organizationID) || rc.CanActForOrganization(permission, organizationID)
}

func scanArtifact(row pgx.Row) (Artifact, error) {
	var a Artifact
	var raw []byte
	err := row.Scan(&a.ID, &a.AuthorizationID, &a.RequestID, &a.Revision, &a.TemplateVersion,
		&a.ContentSHA256, &a.DocumentID, &a.GeneratedAt, &a.GeneratedBy, &raw)
	if err != nil {
		return Artifact{}, err
	}
	if err := json.Unmarshal(raw, &a.Snapshot); err != nil {
		return Artifact{}, err
	}
	return a, nil
}
