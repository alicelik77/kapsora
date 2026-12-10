package api

import (
	"net/http"

	healthhttp "github.com/celikbros/kapsora/internal/health/transport/http"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// The response is a financial source page, not an InpatientStay clinical DTO.
// Bind replay to the exact manage scope and input version without parsing it as a stay.
func (d routerDeps) stayBillingIdempotent(h *healthhttp.Handler, sessions *identityhttp.Middleware) func(http.Handler) http.Handler {
	gate := func(w http.ResponseWriter, r *http.Request) bool {
		fresh, denied := d.currentClinicalReceiptRequest(w, r, []string{healthhttp.PermissionCaseManage}, sessions)
		if denied {
			return true
		}
		return h.StayBillableServiceStoredResultGate(w, fresh)
	}
	return idempotency.Middleware(d.pool, idempotency.Options{
		CommandCode: "inpatient_stay.billable_services.put", Scope: idempotencyScope, Logger: d.logger,
		HashHeaders: []string{"If-Match"}, BeforeStoredResult: gate,
		BeforeStoredResponse: func(w http.ResponseWriter, r *http.Request, _ idempotency.StoredResult) bool { return gate(w, r) },
	})
}
