package api

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthhttp "github.com/celikbros/kapsora/internal/health/transport/http"
	"github.com/celikbros/kapsora/internal/identity"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

func (d routerDeps) idempotentClinicalInvoice(command string, sessions *identityhttp.Middleware,
	resourceGate func(http.ResponseWriter, *http.Request) bool,
	sourceGate ...func(http.ResponseWriter, *http.Request, idempotency.StoredResult) bool,
) func(http.Handler) http.Handler {
	clinicalGate := d.clinicalReceiptGate("INVOICE", false, sessions, "")
	responseGate := clinicalGate
	if command == "invoice.create" || command == "invoice.update" {
		if len(sourceGate) != 1 || sourceGate[0] == nil {
			panic("invoice document receipt gate unavailable")
		}
		responseGate = func(w http.ResponseWriter, r *http.Request, stored idempotency.StoredResult) bool {
			if clinicalGate(w, r, stored) {
				return true
			}
			if stored.Status < 200 || stored.Status >= 300 {
				return false
			}
			// Resolve again after the receipt lock. The saved body's document ID,
			// not the live invoice header, is the source being disclosed on replay.
			fresh, denied := d.currentClinicalReceiptRequest(w, r, []string{"invoice.manage"}, sessions)
			if denied {
				return true
			}
			return sourceGate[0](w, fresh, stored)
		}
	}
	return d.idempotentWithCurrentPermissionsResponseOption(command,
		[]string{"invoice.manage"}, sessions, resourceGate, false,
		responseGate)
}

// idempotentClinical retains a command's existing permission expression on
// replay, then checks the authority required by its actual stored response.
func (d routerDeps) idempotentClinical(command string, permissions []string, sessions *identityhttp.Middleware) func(http.Handler) http.Handler {
	return d.idempotentClinicalWithResourceBase(command, "CLAIM", permissions, false, sessions, command)
}

func (d routerDeps) idempotentClaimAdjustment(sessions *identityhttp.Middleware) func(http.Handler) http.Handler {
	return d.idempotentWithCurrentPermissionsResponseOption("claim.adjust",
		[]string{"claim.financial.review"}, sessions,
		func(http.ResponseWriter, *http.Request) bool { return false }, false,
		d.claimAdjustmentReceiptGate(sessions))
}

func (d routerDeps) idempotentClinicalCase(command, kind string, permissions []string, clinicalPrerequisite bool, sessions *identityhttp.Middleware) func(http.Handler) http.Handler {
	return d.idempotentClinicalWithResourceBase(command, kind, permissions, clinicalPrerequisite, sessions, command)
}

func (d routerDeps) idempotentClinicalReportStay(command, kind string, permissions []string, sessions *identityhttp.Middleware) func(http.Handler) http.Handler {
	return d.idempotentClinicalWithResourceBase(command, kind, permissions, false, sessions, command)
}

func (d routerDeps) idempotentClinicalWithResourceBase(command, kind string, permissions []string, clinicalPrerequisite bool, sessions *identityhttp.Middleware, baseCommand string) func(http.Handler) http.Handler {
	if len(permissions) == 0 {
		panic("clinical receipt permissions unavailable")
	}
	return idempotency.Middleware(d.pool, idempotency.Options{
		CommandCode: command, Scope: idempotencyScope, Logger: d.logger,
		BeforeStoredResult: func(w http.ResponseWriter, r *http.Request) bool {
			_, denied := d.currentClinicalReceiptRequest(w, r, permissions, sessions)
			return denied
		},
		BeforeStoredResponse: d.clinicalReceiptGate(kind, clinicalPrerequisite, sessions, baseCommand),
	})
}

// A second read in the body-aware gate is intentional: each gate stands on
// current database authority, including after an idempotency claim lock wait.
func (d routerDeps) currentClinicalReceiptRequest(w http.ResponseWriter, r *http.Request, permissions []string, sessions *identityhttp.Middleware) (*http.Request, bool) {
	deny := func(request *http.Request, err error) (*http.Request, bool) {
		if sessions != nil {
			sessions.Deny(w, request, err, permissions[0])
		} else {
			identityhttp.WriteAuthError(w, request, err, d.logger)
		}
		return nil, true
	}
	original, ok := identity.FromContext(r.Context())
	if !ok {
		return deny(r, identity.ErrUnauthenticated)
	}
	current, err := d.ident.currentExportContext(r.Context(), original)
	if err != nil {
		return deny(r, err)
	}
	fresh := r.WithContext(identity.WithRequestContext(r.Context(), current))
	var permissionErr error
	for _, permission := range permissions {
		if _, permissionErr = identity.Require(fresh.Context(), permission); permissionErr == nil {
			return fresh, false
		}
	}
	return deny(fresh, permissionErr)
}

func (d routerDeps) clinicalReceiptGate(kind string, clinicalPrerequisite bool, sessions *identityhttp.Middleware, baseCommand string) func(http.ResponseWriter, *http.Request, idempotency.StoredResult) bool {
	return func(w http.ResponseWriter, r *http.Request, stored idempotency.StoredResult) bool {
		// The caller's command permission was refreshed by BeforeStoredResult.
		// Re-resolve here for the response-dependent grant after that callback.
		original, ok := identity.FromContext(r.Context())
		if !ok {
			return d.denyClinicalReceipt(w, r, sessions)
		}
		current, err := d.ident.currentExportContext(r.Context(), original)
		if err != nil {
			return d.denyClinicalReceipt(w, r, sessions)
		}
		fresh := r.WithContext(identity.WithRequestContext(r.Context(), current))
		if stored.Status < 200 || stored.Status >= 300 {
			return false
		}
		if baseCommand != "" {
			switch kind {
			case "CLAIM":
				if d.claimReceiptBaseGate(w, fresh, current, stored, baseCommand, sessions) {
					return true
				}
			case "CASE", "ENCOUNTER", "DIAGNOSES":
				if d.caseReceiptBaseGate(w, fresh, current, stored, baseCommand, sessions) {
					return true
				}
			case "REPORT", "STAY":
				if d.reportStayReceiptBaseGate(w, fresh, current, stored, baseCommand, sessions) {
					return true
				}
			default:
				return d.denyClinicalReceipt(w, fresh, sessions)
			}
		}
		meta := stored.Clinical
		if kind == "DIAGNOSES" {
			var authored struct {
				Items json.RawMessage `json:"items"`
			}
			if err := json.Unmarshal(stored.Body, &authored); err != nil || len(authored.Items) == 0 || authored.Items[0] != '[' {
				return d.denyClinicalReceipt(w, fresh, sessions)
			}
			if meta == nil || meta.Version != 1 || meta.Kind != kind || meta.ResourceID == uuid.Nil ||
				meta.PersonID == uuid.Nil || meta.Projection != "AUTHORING" || !clinicalPrerequisite ||
				(meta.ProviderOrganizationID != nil && *meta.ProviderOrganizationID == uuid.Nil) {
				return d.denyClinicalReceipt(w, fresh, sessions)
			}
			resource := healthapp.ClinicalResource{PersonID: meta.PersonID, ProviderOrganizationID: meta.ProviderOrganizationID}
			if !healthapp.ClinicalGrantFor(current, healthapp.PermissionClinicalRead, resource) {
				return d.denyClinicalReceipt(w, fresh, sessions)
			}
			return false
		}
		var body struct {
			ID         uuid.UUID `json:"id"`
			Projection string    `json:"projection"`
		}
		if err := json.Unmarshal(stored.Body, &body); err != nil {
			return d.denyClinicalReceipt(w, fresh, sessions)
		}
		if meta == nil {
			// A legacy financial response has no protected projection. A legacy
			// clinical or authoring response lacks original resource provenance.
			if !clinicalPrerequisite && body.Projection == "FINANCIAL" {
				return false
			}
			return d.denyClinicalReceipt(w, fresh, sessions)
		}
		if meta.Version != 1 || meta.Kind != kind || meta.ResourceID == uuid.Nil ||
			(meta.Kind != "INVOICE" && meta.PersonID == uuid.Nil) ||
			(meta.ProviderOrganizationID != nil && *meta.ProviderOrganizationID == uuid.Nil) {
			return d.denyClinicalReceipt(w, fresh, sessions)
		}
		if (kind == "CLAIM" || kind == "STAY" || kind == "INVOICE") && meta.ProviderOrganizationID == nil {
			return d.denyClinicalReceipt(w, fresh, sessions)
		}
		if body.ID != meta.ResourceID || body.Projection != meta.Projection ||
			(meta.Projection != "FINANCIAL" && meta.Projection != "CLINICAL") {
			return d.denyClinicalReceipt(w, fresh, sessions)
		}
		resource := healthapp.ClinicalResource{PersonID: meta.PersonID, ProviderOrganizationID: meta.ProviderOrganizationID}
		if kind == "INVOICE" && meta.Sensitive {
			return d.denyClinicalReceipt(w, fresh, sessions)
		}
		if (clinicalPrerequisite || meta.Projection == "CLINICAL") &&
			!healthapp.ClinicalGrantFor(current, healthapp.PermissionClinicalRead, resource) {
			return d.denyClinicalReceipt(w, fresh, sessions)
		}
		if meta.Projection != "CLINICAL" {
			return false
		}
		if kind == "INVOICE" {
			// Invoice descriptions use STANDARD classification and the invoice
			// routes do not parse health access headers. Only its provider-scoped
			// clinical grant is an additional replay requirement.
			return false
		}
		if meta.Sensitive {
			if !healthapp.ClinicalGrantFor(current, healthapp.PermissionSensitiveRead, resource) {
				return d.denyClinicalReceipt(w, fresh, sessions)
			}
		}
		return healthhttp.NewHandler(d.health, sessions, d.logger).StoredClinicalReceiptAccessGate(w, fresh, meta.Sensitive)
	}
}

func (d routerDeps) denyClinicalReceipt(w http.ResponseWriter, r *http.Request, sessions *identityhttp.Middleware) bool {
	if sessions != nil {
		sessions.Deny(w, r, identity.ErrPermissionDenied, healthapp.PermissionClinicalRead)
	} else {
		identityhttp.WriteAuthError(w, r, identity.ErrPermissionDenied, d.logger)
	}
	return true
}
