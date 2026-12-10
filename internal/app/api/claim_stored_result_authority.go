package api

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	claimapp "github.com/celikbros/kapsora/internal/claim/application"
	"github.com/celikbros/kapsora/internal/claim/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

func claimReceiptPermission(command string) string {
	switch command {
	case "claim.create", "claim.update", "claim.lines.put":
		return claimapp.PermissionCreate
	case "claim.submit":
		return claimapp.PermissionSubmit
	case "claim.cancel":
		return claimapp.PermissionCancel
	case "claim.adjust":
		return claimapp.PermissionFinancialReview
	default:
		return ""
	}
}

func isClaimReviewCommand(command string) bool {
	switch command {
	case "claim.lines.decide", "claim.approve", "claim.reject", "claim.return":
		return true
	}
	return false
}

func validClaimReviewMetadata(meta *idempotency.ClaimAuthority, command string) bool {
	if meta == nil || !isClaimReviewCommand(command) || meta.Command != command ||
		meta.SourceCaseID != uuid.Nil || meta.AdjustmentID != uuid.Nil {
		return false
	}
	stage := ""
	switch meta.OriginalStatus {
	case domain.StatusPendingMedical:
		stage = domain.StageMedical
	case domain.StatusPendingFinancial:
		stage = domain.StageFinancial
	case domain.StatusAutoAdjudicated:
		if command == "claim.lines.decide" {
			return false
		}
		stage = meta.ReviewStage
	default:
		return false
	}
	if meta.ReviewStage != stage {
		return false
	}
	switch stage {
	case domain.StageMedical:
		return meta.Permission == claimapp.PermissionMedicalReview
	case domain.StageFinancial:
		return meta.Permission == claimapp.PermissionFinancialReview
	default:
		return false
	}
}

// claimReceiptBaseGate checks the exact original claim command after the
// idempotency row's possible lock wait, before the clinical response gate.
func (d routerDeps) claimReceiptBaseGate(w http.ResponseWriter, r *http.Request,
	rc identity.RequestContext, stored idempotency.StoredResult, command string,
	sessions *identityhttp.Middleware,
) bool {
	deny := func() bool { return d.denyClaimReceipt(w, r, sessions) }
	var body struct {
		ID                     uuid.UUID `json:"id"`
		PersonID               uuid.UUID `json:"personId"`
		ProviderOrganizationID uuid.UUID `json:"providerOrganizationId"`
		Projection             string    `json:"projection"`
	}
	if err := json.Unmarshal(stored.Body, &body); err != nil || body.ID == uuid.Nil ||
		body.PersonID == uuid.Nil || body.ProviderOrganizationID == uuid.Nil {
		return deny()
	}
	sourceID := caseReceiptPathID(r, "caseId")
	pathID := caseReceiptPathID(r, "claimId")
	if command == "claim.create" {
		if pathID != uuid.Nil {
			return deny()
		}
	} else if pathID == uuid.Nil || pathID != body.ID || sourceID != uuid.Nil {
		return deny()
	}
	meta := stored.Claim
	permission := claimReceiptPermission(command)
	if isClaimReviewCommand(command) {
		if !validClaimReviewMetadata(meta, command) {
			return deny()
		}
		permission = meta.Permission
	} else if permission == "" {
		return deny()
	}
	if meta != nil {
		if meta.Version != 1 || meta.Command != command || meta.ClaimID != body.ID ||
			meta.PersonID != body.PersonID || meta.ProviderOrganizationID != body.ProviderOrganizationID {
			return deny()
		}
		if command == "claim.create" {
			if sourceID != meta.SourceCaseID {
				return deny()
			}
		} else if meta.SourceCaseID != uuid.Nil {
			return deny()
		}
		if !isClaimReviewCommand(command) && (meta.Permission != "" || meta.ReviewStage != "" ||
			meta.OriginalStatus != "" || meta.AdjustmentID != uuid.Nil) {
			return deny()
		}
	} else {
		// The source association can be changed later; legacy source receipts
		// cannot recover which case route produced their original bytes.
		if sourceID != uuid.Nil || isClaimReviewCommand(command) {
			return deny()
		}
	}
	resource, err := d.claims.StoredClaimReceiptAccess(r.Context(), rc, body.ID, permission, uuid.Nil)
	if err != nil || resource.ClaimID != body.ID || resource.PersonID != body.PersonID ||
		resource.ProviderOrganizationID != body.ProviderOrganizationID {
		return deny()
	}
	if clinical := stored.Clinical; clinical != nil &&
		(clinical.PersonID != resource.PersonID || clinical.ProviderOrganizationID == nil ||
			*clinical.ProviderOrganizationID != resource.ProviderOrganizationID) {
		return deny()
	}
	return false
}

func (d routerDeps) claimAdjustmentReceiptGate(sessions *identityhttp.Middleware) func(http.ResponseWriter, *http.Request, idempotency.StoredResult) bool {
	return func(w http.ResponseWriter, r *http.Request, stored idempotency.StoredResult) bool {
		if stored.Status < 200 || stored.Status >= 300 {
			return false
		}
		deny := func() bool { return d.denyClaimReceipt(w, r, sessions) }
		if stored.Clinical != nil {
			return deny()
		}
		original, ok := identity.FromContext(r.Context())
		if !ok {
			return deny()
		}
		current, err := d.ident.currentExportContext(r.Context(), original)
		if err != nil {
			return deny()
		}
		var body struct {
			Adjustment struct{ ID, ClaimID uuid.UUID } `json:"adjustment"`
			Readiness  struct{ ClaimID uuid.UUID }     `json:"readiness"`
		}
		if err := json.Unmarshal(stored.Body, &body); err != nil ||
			body.Adjustment.ID == uuid.Nil || body.Adjustment.ClaimID == uuid.Nil ||
			body.Readiness.ClaimID != body.Adjustment.ClaimID ||
			caseReceiptPathID(r, "claimId") != body.Adjustment.ClaimID {
			return deny()
		}
		meta := stored.Claim
		if meta != nil && (meta.Version != 1 || meta.Command != "claim.adjust" ||
			meta.ClaimID != body.Adjustment.ClaimID || meta.AdjustmentID != body.Adjustment.ID ||
			meta.PersonID == uuid.Nil || meta.ProviderOrganizationID == uuid.Nil ||
			meta.Permission != "" || meta.ReviewStage != "" || meta.OriginalStatus != "" || meta.SourceCaseID != uuid.Nil) {
			return deny()
		}
		resource, err := d.claims.StoredClaimReceiptAccess(r.Context(), current, body.Adjustment.ClaimID,
			claimapp.PermissionFinancialReview, body.Adjustment.ID)
		if err != nil || resource.ClaimID != body.Adjustment.ClaimID ||
			(meta != nil && (meta.PersonID != resource.PersonID || meta.ProviderOrganizationID != resource.ProviderOrganizationID)) {
			return deny()
		}
		return false
	}
}

func (d routerDeps) denyClaimReceipt(w http.ResponseWriter, r *http.Request, sessions *identityhttp.Middleware) bool {
	if sessions != nil {
		sessions.Deny(w, r, identity.ErrPermissionDenied, claimapp.PermissionRead)
	} else {
		identityhttp.WriteAuthError(w, r, identity.ErrPermissionDenied, d.logger)
	}
	return true
}
