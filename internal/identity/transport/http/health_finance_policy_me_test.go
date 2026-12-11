package identityhttp

import (
	"testing"

	"github.com/celikbros/kapsora/internal/identity/application"
)

func TestTenantContextBodyIncludesHealthFinancePolicyCapabilities(t *testing.T) {
	body := tenantContextBody(application.TenantContext{CanReadHealthFinancePolicy: true, CanDraftHealthFinancePolicy: true, CanPublishHealthFinancePolicy: false})
	if !body.CanReadHealthFinancePolicy || !body.CanDraftHealthFinancePolicy || body.CanPublishHealthFinancePolicy {
		t.Fatalf("policy capability projection: %+v", body)
	}
}
