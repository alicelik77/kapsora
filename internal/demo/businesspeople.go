package demo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authorizationapp "github.com/celikbros/kapsora/internal/authorization/application"
	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	benefiteligibility "github.com/celikbros/kapsora/internal/benefit/eligibility"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthdomain "github.com/celikbros/kapsora/internal/health/domain"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/db"
	servicerequestapp "github.com/celikbros/kapsora/internal/servicerequest/application"
	servicerequestdomain "github.com/celikbros/kapsora/internal/servicerequest/domain"
)

// The people the demo world's care is given to, and the path every claim of theirs takes before
// it is billed: the desk asks whether the person is covered, the clinic asks the payer for the
// service, a medical reviewer approves it, and the approval becomes a hold on the person's
// balance that the claim then draws on. A claim without that path would be approved care that
// spent nothing, which is the one thing a benefit platform's demo may not show.

// demoPatient is one person whose care the demo world bills.
type demoPatient struct {
	label      string // the name the seed's report prints
	person     uuid.UUID
	enrollment uuid.UUID
	// healthCase is the episode of care the claims hang off. Only Melis has one: the other
	// people's claims are single services nobody opened a case for.
	healthCase uuid.UUID
}

// The three other people of the demo world. They are ordinary, obviously invented names, with
// synthetic TCKNs in the same spirit as demoMemberTCKN: the nine digits 30000000n followed by the
// two check digits the TCKN algorithm gives them. Each passes the checksum and belongs to nobody.
//
// They exist so that the invoices of the demo world are not all one woman's: a payer reviewing
// an icmal of eight invoices for the same member would be reviewing a fraud pattern.
var demoPeople = []struct{ key, first, last, tckn string }{
	{"elif", "Elif", "Aksoy", "30000000182"},
	{"onur", "Onur", "Tekin", "30000000250"},
	{"sevgi", "Sevgi", "Durmaz", "30000000328"},
}

// ensureDemoPatients creates the three other people and enrols them in the demo plan the way the
// demo member is enrolled. Melis is the first patient; her person and enrollment are already in
// the scenario.
func (s *seeder) ensureDemoPatients(ctx context.Context, sc *scenario) error {
	sc.patients = map[string]*demoPatient{
		"melis": {label: demoMemberFirstName + " " + demoMemberLastName,
			person: sc.person, enrollment: sc.enrollment},
	}
	for _, p := range demoPeople {
		personID, err := s.ensurePerson(ctx, identity.RequestContext{TenantID: sc.tenant},
			p.first, p.last, p.tckn)
		if err != nil {
			return err
		}
		label := p.first + " " + p.last
		_, enrollmentID, err := s.ensurePersonEnrollment(ctx, sc, personID, label)
		if err != nil {
			return err
		}
		sc.patients[p.key] = &demoPatient{label: label, person: personID, enrollment: enrollmentID}
	}
	return nil
}

// melisStory is the dated path of the demo member's care, from the day the desk asked whether
// she was covered to the physiotherapy the paid icmal bills. Every date is counted back from the
// icmal that bills it: the visit eight days before the billed month ended, the six sessions on
// the days after it, and the invoice the day after the last session.
type melisStory struct {
	visit        time.Time // the GP visit: eligibility, case, encounter, diagnosis, report
	physioFrom   time.Time // the first and the last of the six sessions the paid icmal bills
	physioTo     time.Time
	gpAuth       uuid.UUID
	physioAuth   uuid.UUID
	physioReport uuid.UUID
}

// melisSessions is how many of the ten approved sessions the paid icmal bills. The other four
// stay reserved on her balance, which is what a member's screen of "approved, not yet used"
// looks like.
const (
	melisApprovedSessions = "10"
	melisBilledSessions   = "6"
)

func (s *seeder) melisDates() melisStory {
	_, billedTo := previousMonth(s.today().AddDate(0, 0, -decidedMelisDaysAgo))
	visit := coveredDay(billedTo.AddDate(0, 0, -melisInvoiceDaysBeforeEnd-7), 1)
	return melisStory{
		visit:      visit,
		physioFrom: visit.AddDate(0, 0, 1),
		physioTo:   visit.AddDate(0, 0, 6),
	}
}

// ensureMelisVisit is the clinical half of the demo member's story, in the order it happened: the
// provider desk checks her eligibility, the clinic opens a case and records the visit with its
// diagnosis, the payer approves the visit, the doctor's physiotherapy report is filed and
// approved, and the payer approves ten sessions against it.
//
// Every step is found again by what it produced, so a second run changes nothing.
func (s *seeder) ensureMelisVisit(ctx context.Context, sc *scenario) error {
	melis := sc.patients["melis"]
	story := s.melisDates()
	back := s.clock.at
	defer func() { s.clock.at = back }()
	// The morning of the visit, in the order the desk works: the eligibility check, the request
	// for the visit and its approval (ensureClaimAuthorization, 08:00 and 09:00), the case the
	// desk opens once the visit is approved, the visit itself, the report before noon and its
	// approval after lunch. The sessions' authorization is asked for on the morning of the
	// first session. All of it in office hours: 07:30 UTC is 10:30 in Türkiye, which has kept
	// UTC+3 the whole year round since 2016.
	//
	// The case does not name the visit's request. A case that names a request takes claims
	// on that request's authorization alone (LockClaimAuthorizationLineage), and this one
	// episode carries two: the visit's and the sessions'.
	s.clock.at = at(story.visit, 7, 30)
	if err := s.ensureMelisEligibility(ctx, sc, melis, story.visit); err != nil {
		return err
	}
	var err error
	if story.gpAuth, err = s.ensureClaimAuthorization(ctx, sc, melis, serviceGPVisit, "1",
		story.visit, "melis-gp"); err != nil {
		return err
	}
	s.clock.at = at(story.visit, 9, 5)
	if err := s.ensureDemoHealthCase(ctx, sc, s.clock.at); err != nil {
		return err
	}
	melis.healthCase = sc.healthCase
	if err := s.ensureMelisEncounter(ctx, sc, story.visit); err != nil {
		return err
	}
	s.clock.at = at(story.visit, 11, 0)
	caseID := sc.healthCase
	if story.physioReport, err = s.ensurePhysioReport(ctx, sc, physioReportSpec{
		person: melis.person, who: melis.label, caseID: &caseID, issued: story.visit,
		approve: true,
	}); err != nil {
		return err
	}
	if story.physioAuth, err = s.ensureClaimAuthorization(ctx, sc, melis, servicePhysio,
		melisApprovedSessions, story.physioFrom, "melis-physio"); err != nil {
		return err
	}
	sc.melis = story
	step("member", melis.label, "visit, diagnosis, report and two authorizations ready")
	return nil
}

// ensureMelisEligibility is the provider desk's question on the day of the visit, stored as the
// evaluation the desk's screen shows. The desk's key is the natural key — the gate of every
// request she has stores evaluations of its own — so the question is asked once, and a later run
// is not a second visit.
func (s *seeder) ensureMelisEligibility(ctx context.Context, sc *scenario, melis *demoPatient,
	visit time.Time,
) error {
	var found bool
	if err := db.WithTenantTx(ctx, s.pool, db.TenantContext{TenantID: sc.tenant},
		func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM benefit.eligibility_evaluation
				                WHERE tenant_id = $1 AND idempotency_key = $2)`,
				sc.tenant, melisEligibilityKey(melis)).Scan(&found)
		}); err != nil {
		return fmt.Errorf("look for the eligibility check of %s: %w", melis.label, err)
	}
	if found {
		step("eligible", melis.label, "checked before")
		return nil
	}
	rc := rcOrganization(sc.tenant, sc.provider, sc.hospitalOrg)
	provider, program, enrollment := sc.hospitalOrg, sc.program, melis.enrollment
	amount := benefitdomain.MustQuantity(priceGPVisit)
	result, err := s.biz.eligibility.Check(ctx, rc, benefiteligibility.CheckInput{
		PersonID: melis.person, ProgramID: &program, EnrollmentID: &enrollment,
		ProviderOrganizationID: &provider, ServiceDate: visit,
		Items: []benefiteligibility.RequestItem{{
			ServiceDefinitionID: sc.services[serviceGPVisit],
			Quantity:            benefitdomain.MustQuantity("1"),
			RequestedAmount:     &amount, CurrencyCode: "TRY",
		}},
		IdempotencyKey: melisEligibilityKey(melis),
	})
	if err != nil {
		return fmt.Errorf("check the eligibility of %s: %w", melis.label, err)
	}
	if !result.Eligible {
		return fmt.Errorf("the demo member came out of the eligibility check %s; the provider "+
			"desk would be told she is not covered", result.Outcome)
	}
	step("eligible", melis.label, result.Outcome)
	return nil
}

func melisEligibilityKey(melis *demoPatient) string {
	return "demo-seed:eligibility:" + melis.person.String()
}

// ensureMelisEncounter records the visit inside her case with the diagnosis it ended on: low back
// pain, the reason the physiotherapy report gives.
func (s *seeder) ensureMelisEncounter(ctx context.Context, sc *scenario, visit time.Time) error {
	var encounters int
	var diagnosisCode uuid.UUID
	if err := db.WithTenantTx(ctx, s.pool, db.TenantContext{TenantID: sc.tenant},
		func(ctx context.Context, tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `
				SELECT count(*) FROM health.encounter WHERE tenant_id = $1 AND case_id = $2`,
				sc.tenant, sc.healthCase).Scan(&encounters); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `
				SELECT v.id
				  FROM catalog.code_value v
				  JOIN catalog.code_system cs ON cs.tenant_id = v.tenant_id AND cs.id = v.code_system_id
				 WHERE v.tenant_id = $1 AND cs.code = $2 AND v.code = $3
				 ORDER BY cs.version DESC LIMIT 1`,
				sc.tenant, icd10Code, melisDiagnosisCode).Scan(&diagnosisCode)
		}); err != nil {
		return fmt.Errorf("look for the visit of the demo member: %w", err)
	}
	if encounters > 0 {
		step("health", "visit", "exists")
		return nil
	}
	rc := rcOrganization(sc.tenant, sc.provider, sc.hospitalOrg,
		healthapp.PermissionCaseRead, healthapp.PermissionCaseManage,
		healthapp.PermissionClinicalRead)
	started := at(visit, 9, 15)
	ended := started.Add(30 * time.Minute)
	encounter, err := s.biz.health.CreateEncounter(ctx, rc, healthapp.NewEncounterInput{
		CaseID: sc.healthCase, EncounterType: "OUTPATIENT", StartedAt: started, EndedAt: &ended,
	})
	if err != nil {
		return fmt.Errorf("record the visit of the demo member: %w", err)
	}
	if _, err := s.biz.health.PutDiagnoses(ctx, rc, encounter.Encounter.ID,
		[]healthdomain.DiagnosisInput{{
			CodeValueID: diagnosisCode.String(), DiagnosisType: "PRIMARY",
		}}); err != nil {
		return fmt.Errorf("write the diagnosis of the visit: %w", err)
	}
	step("health", "visit", "recorded, "+melisDiagnosisCode+" primary")
	return nil
}

// melisDiagnosisCode is low back pain, which the seeded ICD-10 subset carries.
const melisDiagnosisCode = "M54.5"

// ensureClaimAuthorization is the hold a claim draws on: the provider desk asks the payer for the
// service, the medical reviewer approves it, and the approval becomes an authorization that
// reserves the person's entitlement. It returns the authorization.
//
// The authorization's idempotency key is the natural key, so the step finds what a first run made
// instead of reserving the person's balance twice. The request and the decision are dated on the
// service day, the morning before the care was given.
func (s *seeder) ensureClaimAuthorization(ctx context.Context, sc *scenario, who *demoPatient,
	serviceCode, quantity string, serviceDay time.Time, key string,
) (uuid.UUID, error) {
	key = "demo-seed:authorization:" + key
	if id, found, err := s.authorizationByKey(ctx, sc.tenant, key); err != nil || found {
		return id, err
	}
	back := s.clock.at
	defer func() { s.clock.at = back }()
	s.clock.at = day(serviceDay).Add(8 * time.Hour)

	desk := rcOrganization(sc.tenant, sc.provider, sc.hospitalOrg,
		servicerequestapp.PermissionRead, servicerequestapp.PermissionCreate,
		servicerequestapp.PermissionSubmit)
	provider := sc.hospitalOrg
	draft, err := s.biz.requests.Create(ctx, desk, servicerequestapp.NewRequestInput{
		RequestType: "DIRECT_SERVICE", PersonID: who.person, ProgramID: sc.program,
		EnrollmentID: who.enrollment, ProviderOrganizationID: &provider,
		ServiceDate: day(serviceDay), Channel: "PROVIDER_PORTAL",
		Items: []servicerequestdomain.ItemInput{{
			ServiceDefinitionID: sc.services[serviceCode].String(),
			RequestedQuantity:   quantity, UnitType: serviceUnit(serviceCode),
			RequestedAmount: serviceTotal(serviceCode, quantity), CurrencyCode: "TRY",
		}},
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("ask the payer for %s for %s: %w", serviceCode, who.label, err)
	}
	submitted, err := s.biz.requests.Submit(ctx, desk, draft.Request.ID, nil, draft.Request.RowVersion)
	if err != nil {
		return uuid.Nil, fmt.Errorf("submit the request of %s for %s: %w", who.label, serviceCode, err)
	}
	request := submitted.Request
	if request.Status == servicerequestdomain.StatusPendingReview {
		s.clock.at = s.clock.at.Add(time.Hour)
		doctor := rcTenant(sc.tenant, sc.doctor, servicerequestapp.PermissionRead,
			servicerequestapp.PermissionReview)
		reason := "Tıbbi gereklilik değerlendirildi."
		approved, err := s.biz.requests.Approve(ctx, doctor, request.ID, servicerequestapp.DecisionInput{
			ReasonCode: "MEDICALLY_NECESSARY", ReasonText: &reason,
			ExpectedVersion: request.RowVersion,
		})
		if err != nil {
			return uuid.Nil, fmt.Errorf("approve the request of %s for %s: %w", who.label, serviceCode, err)
		}
		request = approved.Request
	}
	if request.Status != servicerequestdomain.StatusApproved {
		return uuid.Nil, fmt.Errorf("the request of %s for %s is %s and cannot be authorized",
			who.label, serviceCode, request.Status)
	}
	validFrom := s.clock.at
	// Sixty days on, to the end of that day in Türkiye (23:59:59 at UTC+3). The product reads
	// valid_to as an instant - the expiry sweep compares it with now and the notification
	// prints its date - so the last second of the day is what "valid to that day" means.
	validTo := at(s.baseNow().AddDate(0, 0, 60), 20, 59).Add(59 * time.Second)
	view, err := s.biz.authorizations.Create(ctx,
		rcTenant(sc.tenant, sc.doctor, authorizationapp.PermissionManage),
		authorizationapp.NewAuthorizationInput{
			RequestID: request.ID, ValidFrom: &validFrom, ValidTo: validTo, IdempotencyKey: key,
		})
	if err != nil {
		return uuid.Nil, fmt.Errorf("authorize %s for %s: %w", serviceCode, who.label, err)
	}
	return view.Authorization.ID, nil
}

// authorizationByKey finds the authorization a first run created under the same key.
func (s *seeder) authorizationByKey(ctx context.Context, tenantID uuid.UUID, key string,
) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := db.WithTenantTx(ctx, s.pool, db.TenantContext{TenantID: tenantID},
		func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				SELECT id FROM service.authorization WHERE tenant_id = $1 AND idempotency_key = $2`,
				tenantID, key).Scan(&id)
		})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("look up the authorization %s: %w", key, err)
	}
	return id, true, nil
}

// serviceUnit and serviceTotal are the unit and the tariff total of a quantity of a demo service.
func serviceUnit(serviceCode string) string {
	return map[string]string{
		serviceGPVisit: "COUNT", servicePhysio: "SESSION", serviceMRI: "COUNT",
	}[serviceCode]
}

func serviceTotal(serviceCode, quantity string) string {
	price := map[string]string{
		serviceGPVisit: priceGPVisit, servicePhysio: pricePhysioUnit, serviceMRI: priceMRI,
	}[serviceCode]
	return benefitdomain.MustQuantity(price).Mul(benefitdomain.MustQuantity(quantity)).String()
}
