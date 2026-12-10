package application

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/audit"
	"github.com/celikbros/kapsora/internal/document/domain"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/report/authority"
	reportdomain "github.com/celikbros/kapsora/internal/report/domain"
)

// GetDocument reads one document with its links. A document outside the caller's provider
// scope is not found rather than refused: that it exists at all is somebody else's
// business.
func (s *Service) GetDocument(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (Document, error) {
	return s.GetDocumentWithAccess(ctx, rc, id, DocumentAccess{})
}

func (s *Service) GetDocumentWithAccess(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID, req DocumentAccess,
) (Document, error) {
	scope := scopeOf(rc, PermissionRead)
	if scope.Denied {
		return Document{}, identity.ErrPermissionDenied
	}
	var out Document
	var deniedReport uuid.UUID
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		object, err := s.repo.GetObject(ctx, tx, rc.TenantID, id, scope)
		if err != nil {
			return err
		}
		if err := s.protectedDisclosure(ctx, tx, rc, object.ID); err != nil {
			return err
		}
		deniedReport, err = s.reportDisclosure(ctx, tx, rc, object.ID, req, false, true)
		if err != nil {
			return err
		}
		links, err := s.visibleLinks(ctx, tx, rc.TenantID, object.ID, scope)
		if err != nil {
			return err
		}
		out = projectDocument(Document{Object: object, Links: links}, scope)
		return nil
	})
	if deniedReport != uuid.Nil && (errors.Is(err, healthapp.ErrAccessPurposeRequired) ||
		errors.Is(err, ErrObjectNotFound)) {
		if auditErr := s.reportAuthority.RecordReportAttachmentDenial(ctx, rc, deniedReport, req.health()); auditErr != nil {
			return Document{}, auditErr
		}
	}
	if err != nil {
		return Document{}, err
	}
	return out, nil
}

// ListDocuments pages the tenant's documents, newest first.
func (s *Service) ListDocuments(ctx context.Context, rc identity.RequestContext, f Filter) (Page, error) {
	return s.ListDocumentsWithAccess(ctx, rc, f, DocumentAccess{})
}

func (s *Service) ListDocumentsWithAccess(ctx context.Context, rc identity.RequestContext,
	f Filter, req DocumentAccess,
) (Page, error) {
	scope := scopeOf(rc, PermissionRead)
	if scope.Denied {
		return Page{}, identity.ErrPermissionDenied
	}
	after, pageSize, err := s.paging(f.Cursor, f.Limit)
	if err != nil {
		return Page{}, err
	}
	if f.ScanStatus != "" && !domain.ValidScanStatus(f.ScanStatus) {
		return Page{}, fieldError("scanStatus", "ENUM", "geçerli bir tarama durumu olmalı")
	}
	if f.Classification != "" && !domain.ValidClassification(f.Classification) {
		return Page{}, fieldError("classification", "ENUM", "geçerli bir gizlilik sınıfı olmalı")
	}

	var page Page
	err = s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		eligible := make([]ObjectRecord, 0, pageSize+1)
		cursor := after
		for len(eligible) < pageSize+1 {
			rows, err := s.repo.ListObjects(ctx, tx, rc.TenantID, ObjectQuery{
				Scope: scope, ScanStatus: f.ScanStatus, Classification: f.Classification,
				AggregateType: f.AggregateType, AggregateID: f.AggregateID,
				After: cursor, PageSize: pageSize + 1,
			})
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			for _, object := range rows {
				if err := s.protectedDisclosure(ctx, tx, rc, object.ID); err != nil {
					if errors.Is(err, ErrObjectNotFound) {
						continue
					}
					return err
				}
				_, err := s.reportDisclosure(ctx, tx, rc, object.ID, req, true, false)
				if err == nil {
					eligible = append(eligible, object)
				}
				if err != nil && !errors.Is(err, ErrObjectNotFound) &&
					!errors.Is(err, healthapp.ErrAccessPurposeRequired) {
					return err
				}
				if len(eligible) == pageSize+1 {
					break
				}
			}
			last := objectCursor(rows[len(rows)-1])
			cursor = &last
			if len(rows) < pageSize+1 {
				break
			}
		}
		if len(eligible) > pageSize {
			eligible = eligible[:pageSize]
			page.NextCursor = s.cursors.Encode(objectCursor(eligible[len(eligible)-1]))
		}
		page.Items = make([]Document, 0, len(eligible))
		for _, object := range eligible {
			if err := s.protectedDisclosure(ctx, tx, rc, object.ID); err != nil {
				return err
			}
			if _, err := s.reportDisclosure(ctx, tx, rc, object.ID, req, true, true); err != nil {
				return err
			}
			links, err := s.visibleLinks(ctx, tx, rc.TenantID, object.ID, scope)
			if err != nil {
				return err
			}
			page.Items = append(page.Items, projectDocument(Document{Object: object, Links: links}, scope))
		}
		return nil
	})
	if err != nil {
		return Page{}, err
	}
	return page, nil
}

// DownloadRequest is why somebody is opening a document. Both fields travel into the
// access event: "who read this" without "why" is not an answer a data protection review
// can use (v1.2 11.10).
type DownloadRequest struct {
	PurposeCode string
	ReasonText  string
}

// Download answers a secure byte route, and only for a
// document that has been scanned clean. Every call writes an audit.access_event carrying
// the document's classification and the reason it was opened; a HEALTH-classified document
// writes a second, separate event, because who opened clinical material is a question
// asked on its own.
//
// The permission the link names is checked here rather than in the transport, because it
// is a property of the document: a clinical attachment is clinical wherever it is reached
// from, and a caller who may read documents in general is not thereby allowed this one.
func (s *Service) Download(ctx context.Context, rc identity.RequestContext, id uuid.UUID,
	req DownloadRequest,
) (objectstore.PresignedURL, Document, error) {
	if err := domain.ValidateDownloadReason(req.ReasonText); err != nil {
		return objectstore.PresignedURL{}, Document{}, err
	}
	scope := scopeOf(rc, PermissionRead)
	// A member must establish its logical person owner before the object, links,
	// or export relation are inspected. Staff may reach a rendered export through
	// report.export alone; its persisted export row supplies that separate gate.
	if rc.App == identity.AppMember && scope.Denied {
		return objectstore.PresignedURL{}, Document{}, identity.ErrPermissionDenied
	}
	if rc.App != identity.AppMember {
		if rc.App != identity.AppProvider && rc.App != identity.AppBackoffice {
			return objectstore.PresignedURL{}, Document{}, identity.ErrPermissionDenied
		}
		exportScope := authority.For(rc, authority.Export)
		if scope.Denied && !exportScope.Tenant && len(exportScope.Organizations) == 0 {
			return objectstore.PresignedURL{}, Document{}, identity.ErrPermissionDenied
		}
	}

	var (
		url          objectstore.PresignedURL
		out          Document
		deniedReport uuid.UUID
	)
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		objectScope := Scope{}
		if scope.Member() {
			objectScope = scope
		}
		object, err := s.repo.GetObject(ctx, tx, rc.TenantID, id, objectScope)
		if err != nil {
			return err
		}
		pending, err := s.repo.PurgePending(ctx, tx, rc.TenantID, object.ID)
		if err != nil {
			return err
		}
		if pending {
			return ErrPurged
		}
		links, err := s.repo.ListLinks(ctx, tx, rc.TenantID, object.ID)
		if err != nil {
			return err
		}
		out.Object = object
		// The export row, rather than a mutable document link, owns the file's
		// provider, kind and expiry. This also protects older links with no
		// required_permission and rows whose link has been removed.
		exportTTL, isExport, err := s.exportDownloadTTL(ctx, tx, rc, object.ID, links)
		if err != nil {
			return err
		}
		if !isExport && !scope.Member() {
			// Existing document organization rules still apply to ordinary files.
			if scope.Denied {
				return ErrObjectNotFound
			}
			if _, err := s.repo.GetObject(ctx, tx, rc.TenantID, id, scope); err != nil {
				return err
			}
		}
		if err := s.protectedDisclosure(ctx, tx, rc, object.ID); err != nil {
			return err
		}
		deniedReport, err = s.reportDisclosure(ctx, tx, rc, object.ID,
			DocumentAccess{PurposeCode: req.PurposeCode, ReasonText: req.ReasonText}, false, true)
		if err != nil {
			return err
		}

		if missing := missingLinkPermission(rc, links); missing != "" {
			return ErrLinkPermission
		}
		visible, err := s.visibleLinks(ctx, tx, rc.TenantID, object.ID, scope)
		if err != nil {
			return err
		}
		out = projectDocument(Document{Object: object, Links: visible}, scope)
		if err := downloadableOrError(object); err != nil {
			return err
		}

		ttl := s.storage.DownloadTTL
		if exportTTL > 0 && exportTTL < ttl {
			ttl = exportTTL
		}
		// The URL names the caller's logical document, never its physical key.
		// ExpiresAt is a refresh hint for the ticket; the authenticated byte route
		// rechecks current authority and export expiry on every request.
		url = objectstore.PresignedURL{URL: "/api/v1/documents/" + object.ID.String() + "/bytes", Method: "GET", ExpiresAt: s.now().Add(ttl)}
		if err := s.recordAccess(ctx, tx, rc, object, req, audit.OutcomeSuccess); err != nil {
			return err
		}
		if object.Classification == domain.ClassHealth {
			// The separate event v1.2 11.10 asks for. It is an ACCESS-category audit.event
			// rather than a second access_event so a health access report can be produced
			// without reading every download the tenant ever made.
			if err := s.audit.Record(ctx, tx, audit.Event{
				TenantID: nullUUID(rc.TenantID), ActorID: nullUUID(rc.Principal.ActorID),
				MembershipID: nullUUID(rc.MembershipID), Category: audit.CategoryAccess,
				ActionCode: "document.download.health", ResourceType: domain.AggregateType,
				ResourceID: nullUUID(object.ID), Outcome: audit.OutcomeSuccess,
				PurposeCode: req.PurposeCode,
				Detail: map[string]any{
					"classification": object.Classification,
					"link_count":     len(links),
				},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if deniedReport != uuid.Nil && (errors.Is(err, healthapp.ErrAccessPurposeRequired) ||
		errors.Is(err, ErrObjectNotFound)) {
		if auditErr := s.reportAuthority.RecordReportAttachmentDenial(ctx, rc, deniedReport,
			DocumentAccess{PurposeCode: req.PurposeCode, ReasonText: req.ReasonText}.health()); auditErr != nil {
			return objectstore.PresignedURL{}, Document{}, auditErr
		}
	}
	if errors.Is(err, ErrLinkPermission) {
		// A denied read of a clinical document is exactly the row a security review looks
		// for, so it is written in a transaction of its own: the refusal rolls the first
		// one back, and an audit row that rolls back with the thing it was auditing is an
		// audit row nobody ever sees.
		if auditErr := s.recordDenial(ctx, rc, out.Object, req); auditErr != nil {
			return objectstore.PresignedURL{}, Document{}, auditErr
		}
		return objectstore.PresignedURL{}, Document{}, err
	}
	if err != nil {
		return objectstore.PresignedURL{}, Document{}, err
	}
	return url, out, nil
}

// OpenBytes repeats every Download authority check for the actual byte request.
// A session, parent record, export, or permission revoked after URL creation cannot
// be bypassed by retaining the URL.
func (s *Service) OpenBytes(ctx context.Context, rc identity.RequestContext, id uuid.UUID, req DownloadRequest) (io.ReadCloser, Document, error) {
	_, doc, err := s.Download(ctx, rc, id, req)
	if err != nil {
		return nil, Document{}, err
	}
	body, err := s.store.Open(ctx, s.storage.SecureBucket, doc.Object.ObjectKey)
	if err != nil {
		return nil, Document{}, storeError("open secure document", err)
	}
	return body, doc, nil
}

func (s *Service) exportDownloadTTL(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	documentID uuid.UUID, links []LinkRecord,
) (time.Duration, bool, error) {
	relations, err := s.repo.DocumentExportAuthorities(ctx, tx, rc.TenantID, documentID)
	if err != nil {
		return 0, false, err
	}
	for _, link := range links {
		if link.AggregateType != "EXPORT" && link.DocumentTypeCode != "EXPORT" {
			continue
		}
		found := false
		for _, relation := range relations {
			if relation.ID == link.AggregateID {
				found = true
				break
			}
		}
		if !found {
			return 0, true, ErrObjectNotFound
		}
	}
	var shortest time.Duration
	now := s.now().UTC()
	for _, relation := range relations {
		if !authority.For(rc, authority.Export).Allows(relation.ProviderOrganizationID) ||
			(reportdomain.SensitiveKind(relation.Kind) &&
				!authority.For(rc, authority.ExportSensitive).Allows(relation.ProviderOrganizationID)) ||
			relation.Status != reportdomain.ExportReady || !now.Before(relation.ExpiresAt) {
			return 0, true, ErrObjectNotFound
		}
		remaining := relation.ExpiresAt.Sub(now)
		if shortest == 0 || remaining < shortest {
			shortest = remaining
		}
	}
	return shortest, len(relations) > 0, nil
}

// recordDenial writes the denied access event outside the rolled-back transaction.
func (s *Service) recordDenial(ctx context.Context, rc identity.RequestContext,
	object ObjectRecord, req DownloadRequest,
) error {
	return s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		return s.recordAccess(ctx, tx, rc, object, req, audit.OutcomeDenied)
	})
}

// recordAccess writes the audit.access_event a download produces, whichever way it went.
func (s *Service) recordAccess(ctx context.Context, tx pgx.Tx, rc identity.RequestContext,
	object ObjectRecord, req DownloadRequest, outcome audit.Outcome,
) error {
	return s.audit.RecordAccess(ctx, tx, audit.AccessEvent{
		TenantID: rc.TenantID, ActorID: rc.Principal.ActorID,
		MembershipID: nullUUID(rc.MembershipID),
		ResourceType: domain.AggregateType, ResourceID: nullUUID(object.ID),
		AccessType: audit.AccessDownload, Classification: audit.Classification(object.Classification),
		PurposeCode: req.PurposeCode, ReasonText: req.ReasonText, Outcome: outcome,
	})
}

// missingLinkPermission returns the first permission a link requires that the caller does
// not hold, or "". Every link is checked rather than any one of them: a document that is a
// clinical attachment somewhere is a clinical attachment everywhere, and satisfying the
// laxest link would be a way around the strictest.
func missingLinkPermission(rc identity.RequestContext, links []LinkRecord) string {
	for _, link := range links {
		if link.RequiredPermission == nil || *link.RequiredPermission == "" {
			continue
		}
		if !rc.Has(*link.RequiredPermission) {
			return *link.RequiredPermission
		}
	}
	return ""
}

// downloadableOrError turns "not downloadable" into the one reason it is not. The three
// answers are deliberately different: a file still being scanned is a wait, an infected one
// is an incident, and a purged one is gone for good.
func downloadableOrError(object ObjectRecord) error {
	if domain.Downloadable(object.ScanStatus, object.Bucket, object.PurgedAt != nil) {
		return nil
	}
	switch {
	case object.ScanStatus == domain.ScanInfected:
		return ErrInfected
	case object.PurgedAt != nil:
		return ErrPurged
	default:
		return ErrNotScanned
	}
}

// ScanHistory returns the verdicts recorded about a document, newest first. It is what an
// operator reads when a file will not download.
func (s *Service) ScanHistory(ctx context.Context, rc identity.RequestContext, id uuid.UUID) ([]ScanResultRecord, error) {
	return s.ScanHistoryWithAccess(ctx, rc, id, DocumentAccess{})
}

func (s *Service) ScanHistoryWithAccess(ctx context.Context, rc identity.RequestContext,
	id uuid.UUID, req DocumentAccess,
) ([]ScanResultRecord, error) {
	scope := scopeOf(rc, PermissionRead)
	if scope.Denied {
		return nil, identity.ErrPermissionDenied
	}
	var out []ScanResultRecord
	var deniedReport uuid.UUID
	err := s.withTx(ctx, rc, func(ctx context.Context, tx pgx.Tx) error {
		object, err := s.repo.GetObject(ctx, tx, rc.TenantID, id, scope)
		if err != nil {
			return err
		}
		if err := s.protectedDisclosure(ctx, tx, rc, object.ID); err != nil {
			return err
		}
		deniedReport, err = s.reportDisclosure(ctx, tx, rc, object.ID, req, false, true)
		if err != nil {
			return err
		}
		out, err = s.repo.ListScanResults(ctx, tx, rc.TenantID, object.ID)
		return err
	})
	if deniedReport != uuid.Nil && (errors.Is(err, healthapp.ErrAccessPurposeRequired) ||
		errors.Is(err, ErrObjectNotFound)) {
		if auditErr := s.reportAuthority.RecordReportAttachmentDenial(ctx, rc, deniedReport, req.health()); auditErr != nil {
			return nil, auditErr
		}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
