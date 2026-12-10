package api

import (
	"net/http"
	"strings"
	"testing"

	"time"

	"github.com/google/uuid"
)

// Exercise the mounted route with actual session/step-up and grant resolution.
func TestProvisionTemplateHTTPRequiresSeparateCurrentChecker(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return time.Now().UTC() })
	for _, actor := range []string{"maker", "checker"} {
		p.grant(p.tenant, p.actors[actor].member, "PROVISION_TEMPLATE_"+strings.ToUpper(actor),
			[]string{"program.manage", "platform.tenant_settings.manage"})
	}
	path := "/api/v1/programs/" + seed.program.String() + "/provision-templates"
	body := map[string]any{"effectiveFrom": "2026-01-01", "requiresDischarge": true, "sourceRef": "Synthetic policy fixture"}
	headers := map[string]string{"Idempotency-Key": uuid.NewString(), "X-Kapsora-App": "backoffice"}
	before := documentAuthorityReviewRaw(p, "maker", http.MethodPost, path, body, headers)
	if before.Code != http.StatusForbidden {
		t.Fatalf("without step-up: %d %s", before.Code, before.Body.String())
	}
	p.stepUp("maker")
	p.stepUp("checker")
	headers["Idempotency-Key"] = uuid.NewString()
	created := documentAuthorityReviewRaw(p, "maker", http.MethodPost, path, body, headers)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	view := documentAuthorityReviewJSON(t, created)
	if view["effectiveFrom"] != "2026-01-01" || view["requiresDischarge"] != true {
		t.Fatalf("date/bool contract: %v", view)
	}
	activate := path + "/1/activate"
	activateHeaders := map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": created.Header().Get("ETag"), "X-Kapsora-App": "backoffice"}
	self := documentAuthorityReviewRaw(p, "maker", http.MethodPost, activate, nil, activateHeaders)
	if self.Code != http.StatusConflict {
		t.Fatalf("self activation: %d %s", self.Code, self.Body.String())
	}
	activateHeaders["Idempotency-Key"] = uuid.NewString()
	checked := documentAuthorityReviewRaw(p, "checker", http.MethodPost, activate, nil, activateHeaders)
	if checked.Code != http.StatusOK {
		t.Fatalf("checker: %d %s", checked.Code, checked.Body.String())
	}
	if documentAuthorityReviewJSON(t, checked)["status"] != "ACTIVE" {
		t.Fatal("policy not active")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE tenant_id=$1 AND tenant_membership_id=$2`, p.tenant, p.actors["checker"].member)
	replay := documentAuthorityReviewRaw(p, "checker", http.MethodPost, activate, nil, activateHeaders)
	if replay.Code != http.StatusForbidden {
		t.Fatalf("revoked checker replay: %d %s", replay.Code, replay.Body.String())
	}
}
