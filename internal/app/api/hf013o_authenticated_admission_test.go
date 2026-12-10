package api

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	policyapp "github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	policypg "github.com/celikbros/kapsora/internal/healthfinancepolicy/infrastructure/postgres"
)

type hf013oPauseResolver struct {
	enabled         atomic.Bool
	once            sync.Once
	entered, resume chan struct{}
}

func (r *hf013oPauseResolver) ResolveAdmission(ctx context.Context, in policyapp.AdmissionDecisionRequest) (policyapp.AdmissionDecision, error) {
	load := in.LoadPayerContext
	in.LoadPayerContext = func(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, commandDay string) (policyapp.AdmissionPayerContext, error) {
		if r.enabled.Load() {
			r.once.Do(func() { close(r.entered); <-r.resume })
		}
		return load(ctx, tx, tenantID, commandDay)
	}
	return (policypg.AdmissionPolicyResolver{}).ResolveAdmission(ctx, in)
}

// The actual router, IAM session, command transaction, policy resolver and
// preauthorization request are used here. No payer ID is supplied by the client.
func TestHF013oAuthenticatedAdmissionPayerContext(t *testing.T) {
	p := newHF013nPilot(t)
	clock := time.Date(2026, 3, 25, 21, 30, 0, 0, time.UTC) // Istanbul: D=26 March.
	pause := &hf013oPauseResolver{entered: make(chan struct{}), resume: make(chan struct{})}
	seed := hf013nSeedAdmissionWithPolicy(t, p, func() time.Time { return clock }, pause)
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code)
		SELECT tenant_id,role_id,'health.case.manage' FROM iam.access_grant WHERE id=$1`, p.actors["maker"].grant)
	p.stepUp("maker")
	p.stepUp("checker")
	tenantBack := p.content("health.inpatient.backdate_days", "10", nil)
	tenantFuture := p.content("health.inpatient.future_days", "0", nil)
	baseBack := p.content("health.inpatient.backdate_days", "3", nil)
	baseFuture := p.content("health.inpatient.future_days", "30", nil)
	head := p.publish(uuid.Nil, []map[string]any{hf013nEntry(baseBack, "2026-01-01"), hf013nEntry(baseFuture, "2026-01-01")}, false)
	code, readiness, _ := p.request("checker", http.MethodPost, hf013nBase+"/admission-activation/preview",
		map[string]any{"expectedHeadRevisionId": head.String()}, nil)
	if code != 200 || readiness["ready"] != true {
		t.Fatalf("base admission readiness: %d %v", code, readiness)
	}
	base := p.must("checker", http.MethodPost, "/admission-activation", map[string]any{
		"expectedHeadRevisionId": head.String(), "reviewFingerprint": readiness["reviewFingerprint"],
		"tenantZone": "Europe/Istanbul", "dateBasis": "tenant_calendar_day",
		"dateTransitionAck": "utc_to_tenant_calendar_day_v1", "reasonCode": "OPERATING_REQUIREMENT",
	}, head, "hf013o-base-activation-command", 201)
	payerA := hf013oProgramPayer(t, p, seed.program)
	p.h.AdminExec(`UPDATE directory.tenant_organization SET valid_period=daterange('2026-01-01',NULL,'[)')
		WHERE tenant_id=$1 AND id=$2`, p.tenant, payerA)
	sameHeadAdmission := func(key string) uuid.UUID {
		status, body, _ := p.request("maker", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
			"caseId": seed.newCase(), "providerOrganizationId": seed.provider.String(),
			"admissionAt": clock.Format(time.RFC3339), "estimatedDays": 1,
		}, map[string]string{"Idempotency-Key": key, "If-Match": `"none"`})
		if status != 201 {
			t.Fatalf("same-head admission %s: %d %v", key, status, body)
		}
		id := hf013nID(t, body, "id")
		var detail map[string]any
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT detail_json FROM audit.event WHERE tenant_id=$1 AND resource_id=$2 AND action_code='inpatient_stay.create'`, p.tenant, id).Scan(&detail); err != nil {
			t.Fatal(err)
		}
		if detail["policy_decision_backdate_days"] != float64(3) || detail["policy_decision_future_days"] != float64(30) ||
			detail["policy_decision_backdate_content_id"] != baseBack.String() ||
			detail["policy_decision_future_content_id"] != baseFuture.String() {
			t.Fatalf("same-head content values changed across capability: %v", detail)
		}
		return id
	}
	preCapStay := sameHeadAdmission("hf013o-before-capability-admission")
	code, readiness, _ = p.request("checker", http.MethodPost, hf013nBase+"/admission-payer-activation/preview",
		map[string]any{"expectedHeadRevisionId": head.String()}, nil)
	if code != 200 || readiness["ready"] != true || readiness["outcomeParityProven"] != false {
		t.Fatalf("payer capability readiness: %d %v", code, readiness)
	}
	cap := p.must("checker", http.MethodPost, "/admission-payer-activation", map[string]any{
		"expectedHeadRevisionId": head.String(), "reviewFingerprint": readiness["reviewFingerprint"],
		"tenantZone": "Europe/Istanbul", "contextVersion": "admission-payer-context-v1",
		"reasonCode": "OPERATING_REQUIREMENT",
	}, head, "hf013o-payer-capability-command", 201)
	postCapStay := sameHeadAdmission("hf013o-after-capability-admission")
	var preProof, postProof int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM health.stay_admission_payer_context_proof WHERE tenant_id=$1 AND stay_id=$2`, p.tenant, preCapStay).Scan(&preProof); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM health.stay_admission_payer_context_proof WHERE tenant_id=$1 AND stay_id=$2`, p.tenant, postCapStay).Scan(&postProof); err != nil {
		t.Fatal(err)
	}
	if preProof != 0 || postProof != 1 {
		t.Fatalf("capability proof boundary: pre=%d post=%d", preProof, postProof)
	}
	payerB := p.h.CreateTenantOrganization(p.tenant, "Second synthetic payer", "PAYER")
	p.h.AdminExec(`UPDATE directory.tenant_organization SET valid_period=daterange('2026-01-01',NULL,'[)')
		WHERE tenant_id=$1 AND id=$2`, p.tenant, payerB)
	programB, enrollmentB := hf013oSecondProgram(t, p, seed, payerB, "B")
	payerBack := hf013oPayerContent(t, p, payerB, "health.inpatient.backdate_days", "3")
	payerFuture := hf013oPayerContent(t, p, payerB, "health.inpatient.future_days", "0")
	final := hf013oPublish(t, p, head, []map[string]any{
		hf013nEntry(tenantBack, "2026-01-01"), hf013nEntry(tenantFuture, "2026-01-01"),
		hf013nEntry(payerBack, "2026-01-01"), hf013nEntry(payerFuture, "2026-01-01"),
	})
	local := func(day int) time.Time { return time.Date(2026, 3, day, 12, 0, 0, 0, time.FixedZone("TRT", 3*3600)) }
	create := func(program, enrollment uuid.UUID, at time.Time, key string) (int, map[string]any) {
		caseID := seed.newCase()
		if program != seed.program {
			p.h.AdminExec(`UPDATE health.health_case SET program_id=$3,enrollment_id=$4 WHERE tenant_id=$1 AND id=$2`, p.tenant, caseID, program, enrollment)
		}
		status, body, _ := p.request("maker", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
			"caseId": caseID, "providerOrganizationId": seed.provider.String(),
			"admissionAt": at.Format(time.RFC3339), "estimatedDays": 1,
		}, map[string]string{"Idempotency-Key": key, "If-Match": `"none"`})
		return status, body
	}
	for _, tc := range []struct {
		name                string
		program, enrollment uuid.UUID
		at                  time.Time
		want                int
	}{
		{"A D-10", seed.program, seed.enrollment, local(16), 201},
		{"B D-10", programB, enrollmentB, local(16), 422},
		{"A D-11", seed.program, seed.enrollment, local(15), 422},
		{"A D", seed.program, seed.enrollment, local(26), 201},
		{"A future", seed.program, seed.enrollment, local(27), 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := seed.effects()
			status, body := create(tc.program, tc.enrollment, tc.at, "hf013o-"+uuid.NewString())
			if status != tc.want {
				t.Fatalf("%s: status %d want %d body=%v", tc.name, status, tc.want, body)
			}
			if status != 201 && !reflect.DeepEqual(before, seed.effects()) {
				t.Fatalf("denial changed business effects: before=%v after=%v", before, seed.effects())
			}
			if status == 201 {
				id := hf013nID(t, body, "id")
				var gotPayer, gotCap, gotBase, gotHead uuid.UUID
				err := p.h.Admin.QueryRow(context.Background(), `SELECT payer_id,payer_activation_id,base_activation_id,schedule_id
					FROM health.stay_admission_payer_context_proof WHERE tenant_id=$1 AND stay_id=$2`, p.tenant, id).
					Scan(&gotPayer, &gotCap, &gotBase, &gotHead)
				if err != nil || gotPayer != payerA || gotCap != hf013nID(t, cap, "activationId") ||
					gotBase != hf013nID(t, base, "activationId") || gotHead != final {
					t.Fatalf("restricted payer proof: %v payer=%s cap=%s base=%s head=%s", err, gotPayer, gotCap, gotBase, gotHead)
				}
			}
		})
	}
	hf013oAssertLineageLocks(t, p, seed)
	payerC := p.h.CreateTenantOrganization(p.tenant, "Third synthetic payer", "PAYER")
	p.h.AdminExec(`UPDATE directory.tenant_organization SET valid_period=daterange('2026-01-01',NULL,'[)') WHERE tenant_id=$1 AND id=$2`, p.tenant, payerC)
	programC, enrollmentC := hf013oSecondProgram(t, p, seed, payerC, "C")
	cFuture := hf013oPayerContent(t, p, payerC, "health.inpatient.future_days", "2")
	thirdHead := hf013oPublish(t, p, final, []map[string]any{
		hf013nEntry(tenantBack, "2026-01-01"), hf013nEntry(tenantFuture, "2026-01-01"),
		hf013nEntry(payerBack, "2026-01-01"), hf013nEntry(payerFuture, "2026-01-01"),
		hf013nEntry(cFuture, "2026-01-01"),
	})
	for _, tc := range []struct {
		label        string
		at           time.Time
		back, future uuid.UUID
	}{
		{"inherit", local(16), tenantBack, cFuture},
		{"partial", local(28), tenantBack, cFuture},
	} {
		status, body := create(programC, enrollmentC, tc.at, "hf013o-third-"+tc.label)
		if status != 201 {
			t.Fatalf("third payer %s: %d %v", tc.label, status, body)
		}
		var gotPayer, gotBack, gotFuture uuid.UUID
		err := p.h.Admin.QueryRow(context.Background(), `SELECT payer_id,backdate_content_id,future_content_id
			FROM health.stay_admission_payer_context_proof WHERE tenant_id=$1 AND stay_id=$2`,
			p.tenant, hf013nID(t, body, "id")).Scan(&gotPayer, &gotBack, &gotFuture)
		if err != nil || gotPayer != payerC || gotBack != tc.back || gotFuture != tc.future {
			t.Fatalf("third payer %s proof: %v payer=%s back=%s future=%s", tc.label, err, gotPayer, gotBack, gotFuture)
		}
	}
	// The resolver captures a complete head before invoking the health callback.
	// Publish a different head while that callback is blocked; this admission must
	// retain the old head and both old field sources in its protected proof.
	zeroBack := p.content("health.inpatient.backdate_days", "0", nil)
	pause.enabled.Store(true)
	type admissionResult struct {
		status int
		body   map[string]any
	}
	result := make(chan admissionResult, 1)
	caseDuringPublish := seed.newCase()
	go func() {
		status, body, _ := p.request("maker", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
			"caseId": caseDuringPublish, "providerOrganizationId": seed.provider.String(),
			"admissionAt": local(16).Format(time.RFC3339), "estimatedDays": 1,
		}, map[string]string{"Idempotency-Key": "hf013o-publish-during-loader", "If-Match": `"none"`})
		result <- admissionResult{status, body}
	}()
	select {
	case <-pause.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("admission did not reach captured-snapshot callback")
	}
	newHead := hf013oPublish(t, p, thirdHead, []map[string]any{
		hf013nEntry(zeroBack, "2026-01-01"), hf013nEntry(tenantFuture, "2026-01-01"),
		hf013nEntry(payerBack, "2026-01-01"), hf013nEntry(payerFuture, "2026-01-01"),
		hf013nEntry(cFuture, "2026-01-01"),
	})
	close(pause.resume)
	var during admissionResult
	select {
	case during = <-result:
	case <-time.After(10 * time.Second):
		t.Fatal("paused admission did not finish")
	}
	if during.status != 201 {
		t.Fatalf("captured-head admission: %d %v", during.status, during.body)
	}
	var proofHead, proofBack uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT schedule_id,backdate_content_id FROM health.stay_admission_payer_context_proof WHERE tenant_id=$1 AND stay_id=$2`,
		p.tenant, hf013nID(t, during.body, "id")).Scan(&proofHead, &proofBack); err != nil {
		t.Fatal(err)
	}
	if proofHead != thirdHead || proofBack != tenantBack || newHead == thirdHead {
		t.Fatalf("publication mixed into captured decision: old=%s new=%s proof=%s back=%s", thirdHead, newHead, proofHead, proofBack)
	}
	mismatchedCase := seed.newCase()
	p.h.AdminExec(`UPDATE health.health_case SET program_id=$3 WHERE tenant_id=$1 AND id=$2`,
		p.tenant, mismatchedCase, programB)
	beforeMismatch := seed.effects()
	status, body, _ := p.request("maker", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
		"caseId": mismatchedCase, "providerOrganizationId": seed.provider.String(),
		"admissionAt": local(26).Format(time.RFC3339), "estimatedDays": 1,
	}, map[string]string{"Idempotency-Key": "hf013o-plan-program-mismatch", "If-Match": `"none"`})
	if status != 409 || !reflect.DeepEqual(beforeMismatch, seed.effects()) {
		t.Fatalf("plan/program mismatch must fail closed without effects: %d %v", status, body)
	}
	// A payer relationship that ceases to be current cannot inherit the tenant value.
	p.h.AdminExec(`UPDATE directory.tenant_organization SET status='SUSPENDED' WHERE tenant_id=$1 AND id=$2`, p.tenant, payerC)
	beforeInvalidPayer := seed.effects()
	status, body = create(programC, enrollmentC, local(26), "hf013o-invalid-payer-relationship")
	if status != 409 || !reflect.DeepEqual(beforeInvalidPayer, seed.effects()) {
		t.Fatalf("invalid payer relationship must fail closed without effects: %d %v", status, body)
	}
	before := seed.effects()
	status, body, _ = p.request("maker", http.MethodPost, "/api/v1/inpatient-stays/", map[string]any{
		"caseId": seed.newCase(), "providerOrganizationId": seed.provider.String(),
		"payerId": payerB.String(), "admissionAt": local(16).Format(time.RFC3339), "estimatedDays": 1,
	}, map[string]string{"Idempotency-Key": "hf013o-forged-payer", "If-Match": `"none"`})
	if status < 400 || !reflect.DeepEqual(before, seed.effects()) {
		t.Fatalf("client payer injection must be rejected without effects: %d %v", status, body)
	}
	// The proof insert precedes the final stay audit inside the same command tx.
	// A forced audit failure must take the proof, stay and request down together.
	p.h.AdminExec(`CREATE FUNCTION public.hf013o_reject_stay_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'forced stay audit failure'; END $$`)
	p.h.AdminExec(`CREATE TRIGGER hf013o_reject_stay_audit BEFORE INSERT ON audit.event
		FOR EACH ROW WHEN (NEW.action_code='inpatient_stay.create')
		EXECUTE FUNCTION public.hf013o_reject_stay_audit()`)
	var proofsBefore, proofsAfter int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM health.stay_admission_payer_context_proof WHERE tenant_id=$1`, p.tenant).Scan(&proofsBefore); err != nil {
		t.Fatal(err)
	}
	before = seed.effects()
	status, body = create(seed.program, seed.enrollment, local(26), "hf013o-audit-rollback-command")
	if status < 400 || !reflect.DeepEqual(before, seed.effects()) {
		t.Fatalf("audit failure must roll back stay/request/audit: %d %v", status, body)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM health.stay_admission_payer_context_proof WHERE tenant_id=$1`, p.tenant).Scan(&proofsAfter); err != nil {
		t.Fatal(err)
	}
	if proofsAfter != proofsBefore {
		t.Fatalf("audit failure left protected proof: before=%d after=%d", proofsBefore, proofsAfter)
	}
}

func hf013oAssertLineageLocks(t *testing.T, p *hf013nPilot, seed *hf013nAdmissionSeed) {
	t.Helper()
	ctx := context.Background()
	caseID := uuid.MustParse(seed.newCase())
	command, err := p.h.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = command.Rollback(ctx) }()
	lineage, err := healthpg.NewStays().LockAdmissionPayerContext(ctx, command, p.tenant,
		caseID, healthapp.Scope{}, "2026-03-26")
	if err != nil || lineage.ProgramID != seed.program || lineage.EnrollmentID != seed.enrollment {
		t.Fatalf("lock actual admission lineage: %v %+v", err, lineage)
	}
	for _, mutation := range []struct {
		label, sql string
		id         uuid.UUID
	}{
		{"program payer", `UPDATE benefit.program SET payer_tenant_organization_id=payer_tenant_organization_id WHERE tenant_id=$1 AND id=$2`, seed.program},
		{"enrollment plan", `UPDATE benefit.enrollment SET plan_id=plan_id WHERE tenant_id=$1 AND id=$2`, seed.enrollment},
	} {
		writer, err := p.h.Admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = writer.Exec(ctx, `SET LOCAL lock_timeout='100ms'`); err != nil {
			t.Fatal(err)
		}
		_, err = writer.Exec(ctx, mutation.sql, p.tenant, mutation.id)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			t.Fatalf("%s committed while admission held lineage: %v", mutation.label, err)
		}
		_ = writer.Rollback(ctx)
	}
}

func hf013oProgramPayer(t *testing.T, p *hf013nPilot, program uuid.UUID) uuid.UUID {
	t.Helper()
	var payer uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT payer_tenant_organization_id FROM benefit.program WHERE tenant_id=$1 AND id=$2`, p.tenant, program).Scan(&payer); err != nil {
		t.Fatal(err)
	}
	return payer
}

func hf013oSecondProgram(t *testing.T, p *hf013nPilot, seed *hf013nAdmissionSeed, payer uuid.UUID, suffix string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	var sponsor, membership, program, plan, version, enrollment, definition, account uuid.UUID
	q := p.h.Admin
	ctx := context.Background()
	if err := q.QueryRow(ctx, `SELECT sponsor_tenant_organization_id FROM benefit.program WHERE tenant_id=$1 AND id=$2`, p.tenant, seed.program).Scan(&sponsor); err != nil {
		t.Fatal(err)
	}
	if err := q.QueryRow(ctx, `SELECT sponsor_membership_id FROM benefit.enrollment WHERE tenant_id=$1 AND id=$2`, p.tenant, seed.enrollment).Scan(&membership); err != nil {
		t.Fatal(err)
	}
	seed.scan(&program, `INSERT INTO benefit.program(tenant_id,sponsor_tenant_organization_id,payer_tenant_organization_id,code,name,program_type,status,valid_period) VALUES($1,$2,$3,$4,$5,'BENEFIT','ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, sponsor, payer, "PRG_"+suffix, "Program "+suffix)
	seed.scan(&plan, `INSERT INTO benefit.plan(tenant_id,program_id,code,name,status) VALUES($1,$2,$3,$4,'ACTIVE') RETURNING id`, p.tenant, program, "PLAN_"+suffix, "Plan "+suffix)
	seed.scan(&version, `INSERT INTO benefit.plan_version(tenant_id,plan_id,version_no,status,valid_period,published_at,published_by) VALUES($1,$2,1,'PUBLISHED',daterange('2026-01-01','2027-01-01','[)'),clock_timestamp(),$3) RETURNING id`, p.tenant, plan, p.actors["maker"].id)
	seed.scan(&enrollment, `INSERT INTO benefit.enrollment(tenant_id,sponsor_membership_id,plan_id,status,valid_period) VALUES($1,$2,$3,'ACTIVE',daterange('2026-01-01',NULL,'[)')) RETURNING id`, p.tenant, membership, plan)
	seed.scan(&definition, `INSERT INTO benefit.entitlement_definition(tenant_id,plan_version_id,code,name,unit_type,period_type,initial_quantity) VALUES($1,$2,'INPATIENT_DAY','Hospital day','NIGHT','CALENDAR_YEAR',60) RETURNING id`, p.tenant, version)
	seed.scan(&account, `INSERT INTO benefit.entitlement_account(tenant_id,enrollment_id,entitlement_definition_id,benefit_period,total_granted,available_quantity) VALUES($1,$2,$3,daterange('2026-01-01','2027-01-01','[)'),60,60) RETURNING id`, p.tenant, enrollment, definition)
	p.h.AdminExec(`INSERT INTO benefit.entitlement_ledger(tenant_id,entitlement_account_id,movement_type,effective_at,delta_total,delta_available,reference_type,reference_id,idempotency_key) VALUES($1,$2,'GRANT',clock_timestamp(),60,60,'ENROLLMENT',$3,$4)`, p.tenant, account, enrollment, "pilot:grant-"+suffix)
	return program, enrollment
}

func hf013oPayerContent(t *testing.T, p *hf013nPilot, payer uuid.UUID, field, value string) uuid.UUID {
	t.Helper()
	out := p.must("maker", http.MethodPost, "/contents", map[string]any{
		"key": field, "scope": "payer", "payerId": payer.String(), "currency": nil,
		"value": value, "reasonCode": "OPERATING_REQUIREMENT", "supportedAdmissionContextVersion": 1,
	}, uuid.Nil, "hf013o-payer-content-"+uuid.NewString(), 201)
	return hf013nID(t, out, "contentVersionId")
}

func hf013oPublish(t *testing.T, p *hf013nPilot, head uuid.UUID, entries []map[string]any) uuid.UUID {
	t.Helper()
	out := p.must("maker", http.MethodPost, "/schedules", map[string]any{
		"entries": entries, "reasonCode": "OPERATING_REQUIREMENT", "supportedAdmissionContextVersion": 1,
	}, head, "hf013o-payer-submit-"+uuid.NewString(), 201)
	schedule := hf013nID(t, out, "scheduleRevisionId")
	p.must("checker", http.MethodPost, "/schedules/"+schedule.String()+"/publish", map[string]any{
		"reasonCode": "OPERATING_REQUIREMENT", "supportedAdmissionContextVersion": 1,
	}, head, "hf013o-payer-publish-"+uuid.NewString(), 200)
	return schedule
}
