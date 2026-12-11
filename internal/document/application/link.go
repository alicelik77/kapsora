package application

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/document/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// NewLinkInput says which record a document belongs to and what it is there.
type NewLinkInput struct {
	AggregateType    string
	AggregateID      uuid.UUID
	DocumentTypeCode string
	Purpose          string
	// RequiredPermission narrows who may download through this link. Empty means
	// document.read is enough; naming health.clinical.read is how a clinical attachment
	// stops being reachable by everybody who may read documents.
	RequiredPermission string
}

// LinkDocument attaches a document to a record. A link is how a request says "this is the
// invoice"; the same object may be linked to several records, which is what stops the same
// file being uploaded once per place it is needed.
func (s *Service) LinkDocument(ctx context.Context, rc identity.RequestContext,
	documentID uuid.UUID, in NewLinkInput,
) (LinkRecord, error) {
	return s.linkDocument(ctx, rc, documentID, in, false)
}

// LinkBookingEvidence is the desk's narrow alternative to the general document.link grant.
// The repository checks both ends of the link in this transaction, not just the object.
func (s *Service) LinkBookingEvidence(ctx context.Context, rc identity.RequestContext,
	documentID uuid.UUID, in NewLinkInput,
) (LinkRecord, error) {
	if scopeOf(rc, PermissionBookingEvidenceLink).Denied || in.AggregateType != "BOOKING" ||
		in.DocumentTypeCode != "NO_SHOW_EVIDENCE" || in.RequiredPermission != "" {
		return LinkRecord{}, identity.ErrPermissionDenied
	}
	return s.linkDocument(ctx, rc, documentID, in, true)
}

func (s *Service) linkDocument(ctx context.Context, rc identity.RequestContext,
	documentID uuid.UUID, in NewLinkInput, bookingEvidenceOnly bool,
) (LinkRecord, error) {
	if in.AggregateType == "MEDICAL_REPORT" && in.RequiredPermission == "" {
		in.RequiredPermission = "health.clinical.read"
	}
	if in.AggregateType == "SERVICE_REQUEST" && in.DocumentTypeCode == "SIGNED_PROVISION" && in.RequiredPermission == "" {
		in.RequiredPermission = "health.clinical.read"
	}
	if err := domain.ValidateLink(in.AggregateType, in.DocumentTypeCode, in.Purpose,
		in.RequiredPermission); err != nil {
		return LinkRecord{}, err
	}
	if in.AggregateID == uuid.Nil {
		return LinkRecord{}, fieldError("aggregateId", "REQUIRED", "kayıt kimliği verilmeli")
	}

	var out LinkRecord
	var owner *uuid.UUID
	var personOwner *uuid.UUID
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.repo.LockRetentionGraph(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		fresh, err := s.currentContextAfterGraphLock(ctx, tx, rc)
		if err != nil {
			return err
		}
		rc = fresh
		permission := PermissionLink
		if bookingEvidenceOnly {
			permission = PermissionBookingEvidenceLink
		}
		scope := scopeOf(rc, permission)
		if scope.Denied {
			return identity.ErrPermissionDenied
		}
		object, err := s.repo.GetObject(ctx, tx, rc.TenantID, documentID, scope)
		if err != nil {
			return err
		}
		if object.PurgedAt != nil {
			return ErrObjectNotFound
		}
		pending, err := s.repo.PurgePending(ctx, tx, rc.TenantID, object.ID)
		if err != nil {
			return err
		}
		if pending {
			return ErrObjectNotFound
		}
		owner = object.OwnerOrganizationID
		personOwner = object.OwnerPersonID
		if in.AggregateType == "SERVICE_REQUEST" && in.DocumentTypeCode == "SIGNED_PROVISION" {
			var requestPerson uuid.UUID
			var requestProvider *uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT person_id,provider_tenant_organization_id
                FROM service.service_request WHERE tenant_id=$1 AND id=$2`, rc.TenantID, in.AggregateID).
				Scan(&requestPerson, &requestProvider); err != nil {
				return ErrObjectNotFound
			}
			if requestProvider == nil || object.Classification != "HEALTH" ||
				(!rc.CanActForOrganization("authorization.manage", *requestProvider) && !rc.CanActForOrganization("provision.sign", *requestProvider)) ||
				((owner == nil || *owner != *requestProvider) && (personOwner == nil || *personOwner != requestPerson)) ||
				(personOwner != nil && *personOwner != requestPerson) {
				return ErrObjectNotFound
			}
		}
		if scope.Member() {
			if bookingEvidenceOnly || in.AggregateType != "SERVICE_REQUEST" ||
				in.DocumentTypeCode != "RECEIPT" || in.RequiredPermission != "" {
				return identity.ErrPermissionDenied
			}
			allowed, err := s.repo.MemberRequestAllowed(ctx, tx, rc.TenantID, in.AggregateID, *scope.PersonID)
			if err != nil {
				return err
			}
			if !allowed {
				return ErrObjectNotFound
			}
		}
		if bookingEvidenceOnly {
			allowed, err := s.repo.BookingEvidenceLinkAllowed(ctx, tx, rc.TenantID, in.AggregateID, object.ID, scope)
			if err != nil {
				return err
			}
			if !allowed {
				return ErrObjectNotFound
			}
		}
		if in.AggregateType == "MEDICAL_REPORT" {
			if err := s.reportLinkTarget(ctx, tx, rc, in.AggregateID); err != nil {
				return err
			}
		}
		if in.AggregateType == "INVOICE" {
			if err := s.invoiceLinkTarget(ctx, tx, rc, in.AggregateID); err != nil {
				return err
			}
		}
		out, err = s.repo.CreateLink(ctx, tx, rc.TenantID, NewLinkRow{
			ObjectID: object.ID, AggregateType: in.AggregateType, AggregateID: in.AggregateID,
			DocumentTypeCode: in.DocumentTypeCode, Purpose: optionalPtr(in.Purpose),
			RequiredPermission: optionalPtr(in.RequiredPermission),
			ActorID:            actorPtr(rc.Principal.ActorID),
		})
		if err != nil {
			return err
		}
		if in.AggregateType == "INVOICE" {
			if err := s.repo.ProtectInvoiceObject(ctx, tx, rc.TenantID, object.ID, in.AggregateID); err != nil {
				return err
			}
		}
		if in.AggregateType == "MEDICAL_REPORT" {
			if err := s.repo.ProtectReportObject(ctx, tx, rc.TenantID, object.ID, in.AggregateID); err != nil {
				return err
			}
		}
		detail := map[string]any{
			"link_id": out.ID, "aggregate_type": in.AggregateType,
			"aggregate_id": in.AggregateID, "document_type_code": in.DocumentTypeCode,
			"required_permission": in.RequiredPermission,
		}
		if in.AggregateType == "MEDICAL_REPORT" {
			delete(detail, "document_type_code")
		}
		return s.record(ctx, tx, rc, "document.link.create", object.ID, detail)
	})
	if err != nil {
		return LinkRecord{}, err
	}
	branch := "general"
	if bookingEvidenceOnly {
		branch = "booking_evidence"
	}
	idempotency.RecordDocumentAuthority(ctx, idempotency.DocumentAuthority{
		Command: "document.link_create", DocumentID: documentID,
		OwnerKnown: true, OwnerOrganizationID: owner,
		OwnerPersonKnown: rc.App == identity.AppMember && personOwner != nil,
		OwnerPersonID:    memberReceiptPerson(rc, personOwner), Branch: branch,
		LinkID: out.ID, AggregateType: out.AggregateType, AggregateID: out.AggregateID,
		DocumentTypeCode:   out.DocumentTypeCode,
		RequiredPermission: in.RequiredPermission,
	})
	return out, nil
}

// LinkRenderedExport is the report worker's narrowly sourced link command.
// The persisted export and platform-rendered object must agree before a link is
// created. No actorless context is accepted by the public LinkDocument method.
func (s *Service) LinkRenderedExport(ctx context.Context, source RenderedExportSource,
	purpose string,
) (LinkRecord, error) {
	tenantID, exportID, documentID, kind := source.tenantID, source.exportID, source.documentID, source.kind
	if tenantID == uuid.Nil || exportID == uuid.Nil || documentID == uuid.Nil || kind == "" {
		return LinkRecord{}, identity.ErrPermissionDenied
	}
	var out LinkRecord
	err := s.withSystemTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.repo.LockRetentionGraph(ctx, tx, tenantID); err != nil {
			return err
		}
		allowed, err := s.repo.RenderedExportLinkSourceAllowed(ctx, tx, tenantID, exportID, documentID, kind)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrObjectNotFound
		}
		pending, err := s.repo.PurgePending(ctx, tx, tenantID, documentID)
		if err != nil {
			return err
		}
		if pending {
			return ErrObjectNotFound
		}
		out, err = s.repo.CreateLink(ctx, tx, tenantID, NewLinkRow{
			ObjectID: documentID, AggregateType: "EXPORT", AggregateID: exportID,
			DocumentTypeCode: "EXPORT", Purpose: optionalPtr(purpose),
			RequiredPermission: optionalPtr("report.export"),
		})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, identity.RequestContext{TenantID: tenantID},
			"document.link.create", documentID, map[string]any{
				"link_id": out.ID, "aggregate_type": "EXPORT", "aggregate_id": exportID,
				"document_type_code": "EXPORT", "required_permission": "report.export",
			})
	})
	if err != nil {
		return LinkRecord{}, err
	}
	return out, nil
}

// UnlinkDocument removes one link. The document itself is untouched: a file that is no
// longer this request's invoice is still a file somebody uploaded, and deleting it here
// would delete it from every other record it belongs to as well.
func (s *Service) UnlinkDocument(ctx context.Context, rc identity.RequestContext,
	documentID, linkID uuid.UUID,
) error {
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.repo.LockRetentionGraph(ctx, tx, rc.TenantID); err != nil {
			return err
		}
		fresh, err := s.currentContextAfterGraphLock(ctx, tx, rc)
		if err != nil {
			return err
		}
		rc = fresh
		scope := scopeOf(rc, PermissionLink)
		if scope.Denied {
			return identity.ErrPermissionDenied
		}
		object, err := s.repo.GetObject(ctx, tx, rc.TenantID, documentID, scope)
		if err != nil {
			return err
		}
		links, err := s.repo.ListLinks(ctx, tx, rc.TenantID, object.ID)
		if err != nil {
			return err
		}
		var target *LinkRecord
		for i := range links {
			if links[i].ID == linkID {
				target = &links[i]
				break
			}
		}
		if target == nil {
			return ErrLinkNotFound
		}
		held, err := s.repo.LinkHeldByLegalHold(ctx, tx, rc.TenantID, *target)
		if err != nil {
			return err
		}
		if held {
			return ErrLegalHold
		}
		if target.AggregateType == "MEDICAL_REPORT" {
			if err := s.reportLinkTarget(ctx, tx, rc, target.AggregateID); err != nil {
				return err
			}
			if err := s.repo.ProtectReportObject(ctx, tx, rc.TenantID, object.ID, target.AggregateID); err != nil {
				return err
			}
		}
		if target.AggregateType == "INVOICE" {
			if err := s.invoiceLinkTarget(ctx, tx, rc, target.AggregateID); err != nil {
				return err
			}
			if err := s.repo.ProtectInvoiceObject(ctx, tx, rc.TenantID, object.ID, target.AggregateID); err != nil {
				return err
			}
		}
		var removed bool
		if scope.Member() {
			removed, err = s.repo.DeleteMemberLink(ctx, tx, rc.TenantID, object.ID, linkID, *scope.PersonID)
		} else {
			removed, err = s.repo.DeleteLink(ctx, tx, rc.TenantID, object.ID, linkID)
		}
		if err != nil {
			return err
		}
		if !removed {
			return ErrLinkNotFound
		}
		return s.record(ctx, tx, rc, "document.link.delete", object.ID, map[string]any{
			"link_id": linkID,
		})
	})
}

func memberReceiptPerson(rc identity.RequestContext, person *uuid.UUID) *uuid.UUID {
	if rc.App != identity.AppMember {
		return nil
	}
	return person
}
