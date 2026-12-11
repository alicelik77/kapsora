package demo

import (
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

type panelFiscalPilot struct {
	h                      *dbtest.Harness
	tenant, maker, checker uuid.UUID
}

func newPanelFiscalPilot(t *testing.T) panelFiscalPilot {
	t.Helper()
	h := dbtest.New(t)
	provisioner := identityapp.NewProvisioner(identitypg.NewProvisioningRepository(h.App), nil)
	tenant, err := provisioner.ProvisionTenant(t.Context(), identityapp.ProvisionCommand{Code: "DEMO_A", LegalName: "Synthetic demo", DisplayName: "Synthetic demo"})
	if err != nil {
		t.Fatal(err)
	}
	p := panelFiscalPilot{h: h, tenant: tenant}
	for i, name := range []string{"financial.reviewer", "payer.approver"} {
		actor := h.CreateActor(name, "Synthetic operator")
		h.AdminExec(`UPDATE iam.actor SET identity_issuer='kapsora' WHERE id=$1`, actor)
		h.CreateMembership(tenant, actor)
		role := "FINANCIAL_REVIEWER"
		if i == 0 {
			p.maker = actor
		} else {
			p.checker = actor
			role = "PAYER_APPROVER"
		}
		if _, err = provisioner.GrantRole(t.Context(), identityapp.GrantRoleInput{TenantID: tenant, ActorID: actor, RoleCode: role}); err != nil {
			t.Fatal(err)
		}
		h.AdminExec(`INSERT INTO platform.panel_demo_actor(username,actor_id) VALUES($1,$2)`, name, actor)
	}
	h.AdminExec(`INSERT INTO platform.panel_demo_installation(singleton,fixture_version,status,completed_at) VALUES(true,$1,'COMPLETE',clock_timestamp())`, panelFixtureVersion)
	return p
}

func (p panelFiscalPilot) apply(t *testing.T) {
	t.Helper()
	if err := ensurePanelFiscalExtension(t.Context(), p.h.App, true, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPanelFiscalExtensionOnceAndCurrentAuthority(t *testing.T) {
	p := newPanelFiscalPilot(t)
	var wg sync.WaitGroup
	errors := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); errors <- ensurePanelFiscalExtension(t.Context(), p.h.App, true, nil) }()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	var markers, roles, grants, audit int
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM platform.panel_demo_extension), (SELECT count(*) FROM iam.role WHERE code LIKE 'PANEL_FISCAL_MOCK_%'), (SELECT count(*) FROM iam.access_grant WHERE grant_reason='PANEL_FISCAL_DEMO_EXTENSION'), (SELECT count(*) FROM audit.event WHERE reason_code='PANEL_FISCAL_DEMO_EXTENSION')`).Scan(&markers, &roles, &grants, &audit); err != nil || markers != 1 || roles != 2 || grants != 2 || audit != 4 {
		t.Fatalf("one atomic extension: %d/%d/%d/%d %v", markers, roles, grants, audit, err)
	}
	auth := identityapp.NewAuthorizer(identitypg.NewAuthorizationRepository(p.h.App), identitypg.NewSessionStore(p.h.App), nil, nil)
	resolve := func(actor uuid.UUID, app identity.App) identity.RequestContext {
		t.Helper()
		rc, err := auth.ResolveTenantContext(t.Context(), identity.Session{ID: "demo-test", ActorID: actor, ActiveTenantID: uuid.NullUUID{UUID: p.tenant, Valid: true}}, p.tenant, app, "demo-test")
		if err != nil {
			t.Fatal(err)
		}
		return rc
	}
	maker, checker := resolve(p.maker, identity.AppBackoffice), resolve(p.checker, identity.AppBackoffice)
	if !maker.Has("fiscal.mock.manage") || !maker.Has("fiscal.mock.response.prepare") || !maker.Has("fiscal.signature.verify") || maker.Has("fiscal.mock.response.approve") {
		t.Fatal("maker boundaries")
	}
	if !checker.Has("fiscal.mock.response.approve") || !checker.Has("fiscal.edocument.read") || !checker.Has("document.read") || checker.Has("fiscal.signature.verify") || checker.Has("fiscal.mock.response.prepare") || checker.Has("fiscal.edocument.import") || checker.Has("invoice.manage") {
		t.Fatal("checker boundaries")
	}
	provider := resolve(p.maker, identity.AppProvider)
	if provider.Has("fiscal.mock.manage") {
		t.Fatal("staff simulator leaked to provider lens")
	}
	var unexpected int
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT
	 (SELECT count(*) FROM iam.role_permission rp JOIN iam.role r ON r.id=rp.role_id AND r.tenant_id=rp.tenant_id WHERE r.is_system_role AND rp.permission_code LIKE 'fiscal.mock.%')+
	 (SELECT count(*) FROM billing.invoice)+(SELECT count(*) FROM claim.claim)+(SELECT count(*) FROM billing.payment_record)+(SELECT count(*) FROM iam.credential)`).Scan(&unexpected); err != nil || unexpected != 0 {
		t.Fatalf("extension changed system permissions, financial rows or credentials: %d %v", unexpected, err)
	}
	// Delete one grant/role and narrow the other. The immutable marker survives;
	// subsequent startup must leave all three deliberate changes alone.
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE role_id IN(SELECT id FROM iam.role WHERE code='PANEL_FISCAL_MOCK_MAKER_V1')`)
	p.h.AdminExec(`DELETE FROM iam.role WHERE code='PANEL_FISCAL_MOCK_MAKER_V1'`)
	p.h.AdminExec(`DELETE FROM iam.role_permission WHERE role_id IN(SELECT id FROM iam.role WHERE code='PANEL_FISCAL_MOCK_CHECKER_V1') AND permission_code='fiscal.mock.response.approve'`)
	p.apply(t)
	if resolve(p.maker, identity.AppBackoffice).Has("fiscal.mock.manage") || resolve(p.checker, identity.AppBackoffice).Has("fiscal.mock.response.approve") {
		t.Fatal("restart healed removed authority")
	}
	if _, err := p.h.Admin.Exec(t.Context(), `DELETE FROM platform.panel_demo_extension`); err == nil {
		t.Fatal("extension history was deletable")
	}
	if _, err := p.h.Admin.Exec(t.Context(), `UPDATE platform.panel_demo_extension SET extension_version=2`); err == nil {
		t.Fatal("extension history was mutable")
	}
}

func TestPanelFiscalExtensionRefusesUnownedOrChangedSetup(t *testing.T) {
	for _, test := range []struct{ name, sql string }{
		{"initializing", `UPDATE platform.panel_demo_installation SET status='INITIALIZING',completed_at=NULL`},
		{"unsupported", `UPDATE platform.panel_demo_installation SET fixture_version=99`},
		{"renamed", `UPDATE iam.actor SET identity_subject='renamed' WHERE identity_subject='financial.reviewer'`},
		{"suspended", `UPDATE iam.actor SET status='SUSPENDED' WHERE identity_subject='financial.reviewer'`},
		{"nonhuman", `UPDATE iam.actor SET actor_type='SERVICE_ACCOUNT' WHERE identity_subject='financial.reviewer'`},
		{"membership", `UPDATE iam.tenant_membership SET membership_status='SUSPENDED' WHERE actor_id IN(SELECT id FROM iam.actor WHERE identity_subject='financial.reviewer')`},
		{"baseline", `DELETE FROM iam.role_permission WHERE permission_code='document.read' AND role_id IN(SELECT id FROM iam.role WHERE code='FINANCIAL_REVIEWER')`},
		{"catalog", `DELETE FROM iam.permission WHERE code='fiscal.mock.response.prepare'`},
		{"reserved", `INSERT INTO iam.role(tenant_id,code,name) SELECT id,'PANEL_FISCAL_MOCK_MAKER_V1','Already owned' FROM platform.tenant WHERE code='DEMO_A'`},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := newPanelFiscalPilot(t)
			p.h.AdminExec(test.sql)
			p.apply(t)
			var markers, grants int
			if err := p.h.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM platform.panel_demo_extension),(SELECT count(*) FROM iam.access_grant WHERE grant_reason='PANEL_FISCAL_DEMO_EXTENSION')`).Scan(&markers, &grants); err != nil || markers != 0 || grants != 0 {
				t.Fatalf("ineligible setup changed: %d/%d %v", markers, grants, err)
			}
		})
	}
}

func TestPanelFiscalExtensionRollbackAndDisabled(t *testing.T) {
	p := newPanelFiscalPilot(t)
	if err := ensurePanelFiscalExtension(t.Context(), p.h.App, false, nil); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM platform.panel_demo_extension`).Scan(&count); err != nil || count != 0 {
		t.Fatal("disabled demo extended authority")
	}
	p.h.AdminExec(`CREATE FUNCTION platform.reject_test_extension() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected extension failure'; END $$`)
	p.h.AdminExec(`CREATE TRIGGER reject_test_extension BEFORE INSERT ON platform.panel_demo_extension FOR EACH ROW EXECUTE FUNCTION platform.reject_test_extension()`)
	if err := ensurePanelFiscalExtension(t.Context(), p.h.App, true, nil); err == nil {
		t.Fatal("injected transaction failure was ignored")
	}
	if err := p.h.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM iam.role WHERE code LIKE 'PANEL_FISCAL_MOCK_%')+(SELECT count(*) FROM audit.event WHERE reason_code='PANEL_FISCAL_DEMO_EXTENSION')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial extension survived: %d %v", count, err)
	}
	p.h.AdminExec(`DROP TRIGGER reject_test_extension ON platform.panel_demo_extension`)
	p.apply(t)
}

func TestPanelFiscalActorPinIsImmutable(t *testing.T) {
	p := newPanelFiscalPilot(t)
	replacement := p.h.CreateActor("replacement", "Replacement fixture")
	if _, err := p.h.Admin.Exec(t.Context(), `UPDATE platform.panel_demo_actor SET actor_id=$1 WHERE username='financial.reviewer'`, replacement); dbtest.SQLState(err) != dbtest.SQLStateIntegrityConstraint {
		t.Fatalf("actor pin could be repointed: %v", err)
	}
	if _, err := p.h.Admin.Exec(t.Context(), `DELETE FROM platform.panel_demo_actor WHERE username='financial.reviewer'`); dbtest.SQLState(err) != dbtest.SQLStateIntegrityConstraint {
		t.Fatalf("actor pin could be deleted: %v", err)
	}
	// Interrupted installation's existing ON CONFLICT no-op must remain valid.
	p.h.AdminExec(`INSERT INTO platform.panel_demo_actor(username,actor_id) VALUES('financial.reviewer',$1) ON CONFLICT(username) DO UPDATE SET actor_id=EXCLUDED.actor_id WHERE platform.panel_demo_actor.actor_id=EXCLUDED.actor_id`, p.maker)
}
