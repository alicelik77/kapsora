package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// caseReceiptBaseGate checks the original stored parent through current
// health.case.manage authority after the idempotency claim has been acquired.
// It runs for financial, clinical and diagnosis-authoring success receipts.
func (d routerDeps) caseReceiptBaseGate(w http.ResponseWriter, r *http.Request,
	rc identity.RequestContext, stored idempotency.StoredResult, command string,
	sessions *identityhttp.Middleware,
) bool {
	deny := func() bool { return d.denyCaseReceipt(w, r, sessions) }
	var (
		kind       string
		resourceID uuid.UUID
		bodyPerson uuid.UUID
		bodyOwner  *uuid.UUID
		bodyCaseID uuid.UUID
	)
	switch command {
	case "health_case.create", "health_case.close":
		kind = "CASE"
		var body struct {
			ID                     uuid.UUID  `json:"id"`
			PersonID               uuid.UUID  `json:"personId"`
			ProviderOrganizationID *uuid.UUID `json:"providerOrganizationId"`
		}
		if err := json.Unmarshal(stored.Body, &body); err != nil || body.ID == uuid.Nil || body.PersonID == uuid.Nil {
			return deny()
		}
		resourceID, bodyPerson, bodyOwner = body.ID, body.PersonID, body.ProviderOrganizationID
		if command == "health_case.close" && caseReceiptPathID(r, "caseId") != resourceID {
			return deny()
		}
	case "health_encounter.create", "health_encounter.end":
		kind = "ENCOUNTER"
		var body struct {
			ID     uuid.UUID `json:"id"`
			CaseID uuid.UUID `json:"caseId"`
		}
		if err := json.Unmarshal(stored.Body, &body); err != nil || body.ID == uuid.Nil || body.CaseID == uuid.Nil {
			return deny()
		}
		resourceID, bodyCaseID = body.ID, body.CaseID
		if command == "health_encounter.end" && caseReceiptPathID(r, "encounterId") != resourceID {
			return deny()
		}
		if command == "health_encounter.create" && caseReceiptPathID(r, "caseId") != bodyCaseID {
			return deny()
		}
	case "health_diagnosis.put":
		kind = "DIAGNOSES"
		resourceID = caseReceiptPathID(r, "encounterId")
		if resourceID == uuid.Nil {
			return deny()
		}
		var body struct {
			Items []struct {
				EncounterID uuid.UUID `json:"encounterId"`
			} `json:"items"`
		}
		if err := json.Unmarshal(stored.Body, &body); err != nil || body.Items == nil {
			return deny()
		}
		for _, item := range body.Items {
			if item.EncounterID != resourceID {
				return deny()
			}
		}
	default:
		return deny()
	}
	resource, err := d.health.StoredCaseReceiptAccess(r.Context(), rc, kind, resourceID)
	if err != nil {
		return deny()
	}
	if kind == "CASE" && (resource.CaseID != resourceID || resource.PersonID != bodyPerson ||
		!sameReceiptProvider(resource.ProviderOrganizationID, bodyOwner)) {
		return deny()
	}
	if kind == "ENCOUNTER" && resource.CaseID != bodyCaseID {
		return deny()
	}
	if stored.Clinical != nil {
		meta := stored.Clinical
		if meta.Kind != kind || meta.ResourceID != resourceID || meta.PersonID != resource.PersonID ||
			!sameReceiptProvider(meta.ProviderOrganizationID, resource.ProviderOrganizationID) {
			return deny()
		}
	}
	return false
}

func caseReceiptPathID(r *http.Request, key string) uuid.UUID {
	id, err := uuid.Parse(chi.URLParam(r, key))
	if err != nil {
		return uuid.Nil
	}
	return id
}

func sameReceiptProvider(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (d routerDeps) denyCaseReceipt(w http.ResponseWriter, r *http.Request,
	sessions *identityhttp.Middleware,
) bool {
	if sessions != nil {
		sessions.Deny(w, r, identity.ErrPermissionDenied, healthapp.PermissionCaseManage)
	} else {
		identityhttp.WriteAuthError(w, r, identity.ErrPermissionDenied, d.logger)
	}
	return true
}
