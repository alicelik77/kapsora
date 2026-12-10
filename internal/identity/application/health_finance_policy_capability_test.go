package application_test

import (
	"testing"

	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/identity/application"
)

func TestHealthFinancePolicyCapabilityRequiresCorrelatedTenantGrants(t *testing.T) {
	read := application.PermissionHealthFinancePolicyRead
	draft := application.PermissionHealthFinancePolicyDraft
	publish := application.PermissionHealthFinancePolicyPublish
	grant := func(scope string, permissions ...string) application.Grant {
		return application.Grant{Scope: identity.Scope{Type: scope}, Permissions: permissions}
	}
	cases := []struct {
		name                             string
		grants                           application.Grants
		wantRead, wantDraft, wantPublish bool
	}{
		{"none", application.Grants{}, false, false, false},
		{"draft alone", application.Grants{Items: []application.Grant{grant(application.ScopeTenant, draft)}}, false, false, false},
		{"provider grant", application.Grants{Items: []application.Grant{grant("ORGANIZATION", read, draft, publish)}}, false, false, false},
		{"read plus draft", application.Grants{Items: []application.Grant{grant(application.ScopeTenant, read), grant(application.ScopeTenant, draft)}}, true, true, false},
		{"read plus publish", application.Grants{Items: []application.Grant{grant(application.ScopeTenant, read, publish)}}, true, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.grants.CanReadHealthFinancePolicy(); got != c.wantRead {
				t.Fatalf("read=%v", got)
			}
			if got := c.grants.CanDraftHealthFinancePolicy(); got != c.wantDraft {
				t.Fatalf("draft=%v", got)
			}
			if got := c.grants.CanPublishHealthFinancePolicy(); got != c.wantPublish {
				t.Fatalf("publish=%v", got)
			}
		})
	}
}
