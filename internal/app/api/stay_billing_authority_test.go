package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestStayBillingHTTPReceiptRetainsExactManageScope(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time { return time.Date(2026, 3, 16, 12, 0, 0, 0, time.UTC) })
	other := p.h.CreateTenantOrganization(p.tenant, "Other synthetic provider", "PROVIDER")
	grant, _ := p.scopedConsumerActor("staybilling", seed.provider, other, "health.case.manage")
	clinicalReviewGrant(p, "staybilling", "STAY_BILLING_READ", "health.case.read", seed.provider)
	clinicalReviewGrant(p, "staybilling", "STAY_BILLING_CLINICAL", "health.clinical.read", seed.provider)
	created := clinicalReviewRaw(t, p, "staybilling", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
		"caseId": seed.newCase(), "providerOrganizationId": seed.provider.String(), "admissionAt": "2026-03-15T20:00:00Z", "estimatedDays": 1,
	}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if created.Code != 201 {
		t.Fatalf("create stay: %d %s", created.Code, created.Body.String())
	}
	id := uuid.MustParse(documentAuthorityReviewJSON(t, created)["id"].(string))
	var request, service, auth uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT service_request_id FROM health.inpatient_stay WHERE id=$1`, id).Scan(&request); err != nil {
		t.Fatal(err)
	}
	seed.scan(&service, `SELECT id FROM catalog.service_definition WHERE tenant_id=$1 AND code='INPATIENT_DAY'`, p.tenant)
	seed.scan(&auth, `INSERT INTO service.authorization(tenant_id,request_id,authorization_reference,valid_from,valid_to,idempotency_key)
 VALUES($1,$2,$3,'2026-03-15','2026-03-20',$4) RETURNING id`, p.tenant, request, "Q-"+uuid.NewString(), uuid.NewString())
	p.h.AdminExec(`INSERT INTO service.authorization_item(tenant_id,authorization_id,request_item_id,service_definition_id,approved_quantity)
 SELECT i.tenant_id,$2,i.id,i.service_definition_id,1 FROM service.service_request_item i JOIN service.service_request_version v ON v.tenant_id=i.tenant_id AND v.id=i.service_request_version_id WHERE i.tenant_id=$1 AND v.service_request_id=$3`, p.tenant, auth, request)
	p.h.AdminExec(`UPDATE health.inpatient_stay SET status='AUTHORIZED',authorized_days=1,authorization_id=$2 WHERE id=$1`, id, auth)
	p.h.AdminExec(`INSERT INTO health.stay_quantity_profile(tenant_id,program_id,service_definition_id,version_no,basis,tenant_zone,source_reference,effective_from,status,created_by,published_by,published_at)
 VALUES($1,$2,$3,1,'INCLUSIVE_CIVIL_DAYS','Europe/Istanbul','Synthetic API proof','2026-01-01','PUBLISHED',$4,$5,clock_timestamp())`, p.tenant, seed.program, service, p.actors["maker"].id, p.actors["checker"].id)
	var version int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT row_version FROM health.inpatient_stay WHERE id=$1`, id).Scan(&version); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/inpatient-stays/" + id.String()
	choices := clinicalReviewRaw(t, p, "staybilling", http.MethodGet, base+"/quantity-profile-choices", nil, nil)
	if choices.Code != 200 || !bytes.Contains(choices.Body.Bytes(), []byte(service.String())) {
		t.Fatalf("choices: %d %s", choices.Code, choices.Body.String())
	}
	missingRows := clinicalReviewRaw(t, p, "staybilling", http.MethodPost, base+"/discharge", map[string]any{},
		map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": fmt.Sprintf(`"%d"`, version)})
	if missingRows.Code != http.StatusUnprocessableEntity || !bytes.Contains(missingRows.Body.Bytes(), []byte("STAY_BILLING_INVALID")) {
		t.Fatalf("configured stay discharge without billable rows: %d %s", missingRows.Code, missingRows.Body.String())
	}
	var status string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT status FROM health.inpatient_stay WHERE tenant_id=$1 AND id=$2`, p.tenant, id).Scan(&status); err != nil || status != "AUTHORIZED" {
		t.Fatalf("rejected discharge changed stay: %s %v", status, err)
	}
	body := map[string]any{"items": []map[string]any{{"serviceDefinitionId": service, "startDate": "2026-03-15", "endDate": "2026-03-16"}}}
	headers := map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": fmt.Sprintf(`"%d"`, version)}
	first := clinicalReviewRaw(t, p, "staybilling", http.MethodPut, base+"/billable-services", body, headers)
	if first.Code != 200 || !bytes.Contains(first.Body.Bytes(), []byte(`"billingQuantity":"2.000000"`)) {
		t.Fatalf("billable put: %d %s", first.Code, first.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	denied := clinicalReviewRaw(t, p, "staybilling", http.MethodPut, base+"/billable-services", body, headers)
	if denied.Code != 404 || denied.Header().Get("Idempotent-Replayed") == "true" {
		t.Fatalf("scope revoked: %d %s", denied.Code, denied.Body.String())
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),NULL,'[)') WHERE id=$1`, grant)
	replay := clinicalReviewRaw(t, p, "staybilling", http.MethodPut, base+"/billable-services", body, headers)
	if replay.Code != 200 || !bytes.Equal(first.Body.Bytes(), replay.Body.Bytes()) || replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("restored replay: %d %s", replay.Code, replay.Body.String())
	}
	var rows int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM health.stay_billable_service WHERE tenant_id=$1 AND stay_id=$2`, p.tenant, id).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("duplicate rows: %d %v", rows, err)
	}
}
