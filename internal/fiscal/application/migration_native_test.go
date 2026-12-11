package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestFiscalMigrationBackfillsOnlyIntactSystemFinanceRole(t *testing.T) {
	h := dbtest.NewAtVersion(t, 88)
	tenant := h.CreateTenant("FMB" + uuid.NewString()[:6])
	ctx := context.Background()
	role := func(code string, system bool) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name,is_system_role) VALUES($1,$2,$2,$3) RETURNING id`, tenant, code, system).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	intact := role("FINANCIAL_REVIEWER", true)
	custom := role("CUSTOM_FINANCE", false)
	for _, id := range []uuid.UUID{intact, custom} {
		for _, code := range []string{"fiscal.edocument.read", "fiscal.edocument.match", "invoice.manage"} {
			h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,$3)`, tenant, id, code)
		}
	}
	// A system role with a deliberately removed prerequisite stays narrow.
	changedTenant := h.CreateTenant("FMC" + uuid.NewString()[:6])
	var changed uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name,is_system_role) VALUES($1,'FINANCIAL_REVIEWER','Changed finance',true) RETURNING id`, changedTenant).Scan(&changed); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'fiscal.edocument.read')`, changedTenant, changed)
	if _, err := dbmigrate.Up(h.AdminURL); err != nil {
		t.Fatal(err)
	}
	check := func(tenant, id uuid.UUID, want int) {
		t.Helper()
		var got int
		if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code IN ('fiscal.edocument.import','provider.read','document.upload')`, tenant, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("grants for %s = %d, want %d", id, got, want)
		}
	}
	check(tenant, intact, 3)
	check(tenant, custom, 0)
	check(changedTenant, changed, 0)
}
