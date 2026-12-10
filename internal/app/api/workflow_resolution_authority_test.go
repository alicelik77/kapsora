package api

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
	workflowapp "github.com/celikbros/kapsora/internal/workflow/application"
	workflowpg "github.com/celikbros/kapsora/internal/workflow/infrastructure/postgres"
)

// Exercise the production router and its receipt gates, not only service methods.
func TestWorkflowResolutionAuthenticatedReceiptAuthority(t *testing.T) {
	p := newHF013nPilot(t)
	all := []string{"worklist.read", "worklist.claim", "worklist.reassign", "report.read", "settlement.read"}
	grant := p.grant(p.tenant, p.actors["maker"].member, "RESOLUTION_SUPERVISOR", all)
	p.grant(p.tenant, p.actors["checker"].member, "RESOLUTION_TARGET", []string{"worklist.read", "worklist.claim"})
	cursors, err := httpx.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := workflowapp.New(workflowapp.Deps{Pool: p.h.App, Repo: workflowpg.New(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger, RefreshContext: p.ident.currentExportContext})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger, ident: p.ident, workflows: svc, limiter: ratelimit.NewPostgres(p.h.App)})
	queue := uuid.New()
	p.h.AdminExec(`INSERT INTO workflow.work_queue(id,tenant_id,code,name,domain_code,required_permission) VALUES($1,$2,'RESOLUTION','Resolution','HEALTH','worklist.claim')`, queue, p.tenant)
	for _, command := range []string{"recover", "acknowledge-reconciliation"} {
		t.Run(command, func(t *testing.T) {
			item, aggregate := uuid.New(), uuid.New()
			kind := "TEST_TASK"
			if command == "acknowledge-reconciliation" {
				kind = "RECONCILIATION_RUN"
				p.h.AdminExec(`INSERT INTO billing.reconciliation_run(tenant_id,id,scope,period_from,period_to,status,settled_total,open_total,difference,difference_count,differences) VALUES($1,$2,'TENANT','2026-06-14','2026-06-14','DIFFERENCES',125,125,125,1,'[{"reference":"SYNTHETIC"}]')`, p.tenant, aggregate)
			}
			p.h.AdminExec(`INSERT INTO workflow.work_item(id,tenant_id,queue_id,aggregate_type,aggregate_id,title,status,due_at,escalated_at,sla_minutes_snapshot) VALUES($1,$2,$3,$4,$5,'Synthetic receipt authority','ESCALATED',now()-interval '1 day',now(),60)`, item, p.tenant, queue, kind, aggregate)
			body := map[string]any{"reasonCode": "INVESTIGATED", "reasonText": "Synthetic investigation evidence"}
			if command == "recover" {
				body["assigneeActorId"] = p.actors["checker"].id.String()
			}
			path := "/api/v1/work-items/" + item.String() + "/" + command
			headers := map[string]string{"If-Match": `"1"`, "Idempotency-Key": uuid.NewString()}
			status, first, firstHeaders := p.request("maker", http.MethodPost, path, body, headers)
			if status != 200 {
				t.Fatalf("first status=%d body=%v", status, first)
			}
			status, replay, replayHeaders := p.request("maker", http.MethodPost, path, body, headers)
			if status != 200 || !reflect.DeepEqual(first, replay) || firstHeaders.Get("ETag") != replayHeaders.Get("ETag") {
				t.Fatalf("replay status=%d body=%v first=%v etags=%v/%v", status, replay, first, firstHeaders.Get("ETag"), replayHeaders.Get("ETag"))
			}
			var version, events int
			if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version,(SELECT count(*) FROM workflow.status_event WHERE tenant_id=$1 AND aggregate_id=$2) FROM workflow.work_item WHERE tenant_id=$1 AND id=$2`, p.tenant, item).Scan(&version, &events); err != nil {
				t.Fatal(err)
			}
			if version != 2 || events != 1 {
				t.Fatalf("duplicate effect version=%d events=%d", version, events)
			}

			if command == "acknowledge-reconciliation" {
				p.h.AdminExec(`DELETE FROM iam.role_permission WHERE tenant_id=$1 AND permission_code='report.read' AND role_id=(SELECT role_id FROM iam.access_grant WHERE tenant_id=$1 AND id=$2)`, p.tenant, grant)
				deniedStatus, deniedBody, _ := p.request("maker", http.MethodPost, path, body, headers)
				if deniedStatus != http.StatusForbidden {
					t.Fatalf("ACK missing report grant replay=%d body=%v", deniedStatus, deniedBody)
				}
				p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) SELECT tenant_id,role_id,'report.read' FROM iam.access_grant WHERE tenant_id=$1 AND id=$2`, p.tenant, grant)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE tenant_id=$1 AND id=$2`, p.tenant, grant)
			status, denied, _ := p.request("maker", http.MethodPost, path, body, headers)
			if status != http.StatusForbidden {
				t.Fatalf("revoked receipt status=%d body=%v", status, denied)
			}
			p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE tenant_id=$1 AND id=$2`, p.tenant, grant)
			headers["Idempotency-Key"] = uuid.NewString()
			headers["If-Match"] = fmt.Sprintf(`"%d"`, version)
			status, denied, _ = p.request("maker", http.MethodPost, path, body, headers)
			if status != http.StatusConflict {
				t.Fatalf("terminal new key status=%d body=%v", status, denied)
			}
		})
	}
}
