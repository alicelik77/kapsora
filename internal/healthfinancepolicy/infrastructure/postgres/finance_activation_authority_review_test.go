package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identitydomain "github.com/celikbros/kapsora/internal/identity/domain"
	identitypg "github.com/celikbros/kapsora/internal/identity/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestFinanceActivationReplayRechecksCurrentAuthority(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_FINANCE_REPLAY_AUTH")
	_, _, checker, command := financeReviewBaseline(t, h, tenant,
		application.FinanceActivationTuple{FieldKey: domain.ReimbursementDuplicateWindowDays})
	ctx := context.Background()
	var role uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO iam.role(tenant_id,code,name) VALUES($1,'HF_FINANCE_REVIEW','Finance review') RETURNING id`, tenant).Scan(&role); err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES ($1,$2,'health_finance_policy.read'),($1,$2,'health_finance_policy.publish')`, tenant, role)
	h.AdminExec(`INSERT INTO iam.access_grant(tenant_id,tenant_membership_id,role_id,scope_type) VALUES($1,$2,$3,'TENANT')`, tenant, checker.MembershipID, role)
	checker.SessionID = "hf-finance-session-" + uuid.NewString()
	checker.ClientType = identity.ClientBrowser
	checker.App = identity.AppBackoffice
	hash := identitydomain.TokenHash(checker.SessionID)
	h.AdminExec(`INSERT INTO iam.session(id_hash,actor_id,active_tenant_id,expires_at,step_up_until) VALUES($1,$2,$3,clock_timestamp()+interval '1 hour',clock_timestamp()+interval '10 minutes')`, hash, checker.Principal.ActorID, tenant)
	svc := application.NewService(NewPublicationRepository(h.App, identitypg.NewHealthFinancePolicyAuthority(30*time.Minute)))
	first, err := svc.ActivateFinanceField(ctx, checker, command)
	if err != nil || first.ActivationID == uuid.Nil {
		t.Fatalf("authorized activation %+v %v", first, err)
	}
	replay, err := svc.ActivateFinanceField(ctx, checker, command)
	if err != nil || !replay.Replayed || replay.ActivationID != first.ActivationID {
		t.Fatalf("authorized exact replay %+v %v", replay, err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()-interval '1 second' WHERE id_hash=$1`, hash)
	if _, err = svc.ActivateFinanceField(ctx, checker, command); !errors.Is(err, identity.ErrStepUpRequired) {
		t.Fatalf("expired step-up replay: %v", err)
	}
	h.AdminExec(`UPDATE iam.session SET step_up_until=clock_timestamp()+interval '10 minutes' WHERE id_hash=$1`, hash)
	h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND role_id=$2 AND permission_code='health_finance_policy.read'`, tenant, role)
	if _, err = svc.ActivateFinanceField(ctx, checker, command); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("revoked read replay: %v", err)
	}
	h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'health_finance_policy.read')`, tenant, role)
	h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE id_hash=$1`, hash)
	if _, err = svc.ActivateFinanceField(ctx, checker, command); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("revoked session replay: %v", err)
	}
}

func TestFinanceActivationAuditFailureRollsBackTupleAndReceipt(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("HF_FINANCE_AUDIT_ROLLBACK")
	good, _, checker, command := financeReviewBaseline(t, h, tenant,
		application.FinanceActivationTuple{FieldKey: domain.SettlementCheckerThreshold, CurrencySelector: "TRY"})
	ctx := context.Background()
	bad := application.NewService(NewPublicationRepository(h.App, allowPolicy{}, failAudit{}))
	if _, err := bad.ActivateFinanceField(ctx, checker, command); err == nil {
		t.Fatal("finance activation committed despite audit failure")
	}
	var activations, receipts int
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_finance_activation WHERE tenant_id=$1 AND field_key=$2 AND currency_selector='TRY'`,
		tenant, string(domain.SettlementCheckerThreshold)).Scan(&activations); err != nil {
		t.Fatal(err)
	}
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.health_finance_policy_command_receipt WHERE tenant_id=$1 AND operation_code='finance_field.activate'`, tenant).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if activations != 0 || receipts != 0 {
		t.Fatalf("failed audit left activation=%d receipts=%d", activations, receipts)
	}
	if result, err := good.ActivateFinanceField(ctx, checker, command); err != nil || result.ActivationID == uuid.Nil {
		t.Fatalf("same command retry after rollback %+v %v", result, err)
	}
}
