package demo

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/report/authority"
)

func TestDemoReportCallersKeepExplicitAuthority(t *testing.T) {
	tenant, actor, provider, other, person := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	payer := rcTenant(tenant, actor, authority.Read)
	if scope := authority.For(payer, authority.Read); !scope.Tenant || !scope.Allows(&other) {
		t.Fatal("explicit payer report permission lost tenant authority")
	}
	reader := rcOrganization(tenant, actor, provider, authority.Read)
	if scope := authority.For(reader, authority.Read); scope.Tenant || !scope.Allows(&provider) || scope.Allows(&other) {
		t.Fatal("provider report permission lost its organization boundary")
	}
	member := rcPerson(tenant, actor, person, authority.Read)
	if scope := authority.For(member, authority.Read); scope.Tenant || scope.Allows(&provider) {
		t.Fatal("PERSON fixture became a provider report reader")
	}
	for _, rc := range []struct{ read, export bool }{
		{payer.Has(authority.Read), payer.Has(authority.Export)},
		{reader.Has(authority.Read), reader.Has(authority.Export)},
	} {
		if !rc.read || rc.export {
			t.Fatal("report fixture changed explicitly requested permissions")
		}
	}
	unrelated := rcTenant(tenant, actor, authority.Export)
	if scope := authority.For(unrelated, authority.Read); unrelated.Has(authority.Read) || scope.Tenant || scope.Allows(&provider) {
		t.Fatal("unrelated export permission became report-read authority")
	}
}
