package demo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	benefitapp "github.com/celikbros/kapsora/internal/benefit/application"
	benefitdomain "github.com/celikbros/kapsora/internal/benefit/domain"
	catalogapp "github.com/celikbros/kapsora/internal/catalog/application"
	catalogdomain "github.com/celikbros/kapsora/internal/catalog/domain"
	contractapp "github.com/celikbros/kapsora/internal/contract/application"
	contractdomain "github.com/celikbros/kapsora/internal/contract/domain"
	"github.com/celikbros/kapsora/internal/identity"
	partyapp "github.com/celikbros/kapsora/internal/party/application"
	partydomain "github.com/celikbros/kapsora/internal/party/domain"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

// CustomerDemoProfile is an explicit local fixture contract. IDs and codes must both match
// existing records; a similarly named program or another payer cannot be picked accidentally.
// The quantity and tariff are illustrative demo values, never inferred from a payer policy.
type customerDemoProfile struct {
	TenantCode               string    `json:"tenantCode"`
	ProgramID                uuid.UUID `json:"programId"`
	ProgramCode              string    `json:"programCode"`
	ProgramType              string    `json:"programType"`
	OriginalProgramName      string    `json:"originalProgramName"`
	DemoProgramName          string    `json:"demoProgramName"`
	PlanID                   uuid.UUID `json:"planId"`
	PlanCode                 string    `json:"planCode"`
	OriginalPlanName         string    `json:"originalPlanName"`
	DemoPlanName             string    `json:"demoPlanName"`
	PayerID                  uuid.UUID `json:"payerId"`
	SponsorID                uuid.UUID `json:"sponsorId"`
	ProviderOrganizationCode string    `json:"providerOrganizationCode"`
	ServiceCode              string    `json:"serviceCode"`
	EntitlementCode          string    `json:"entitlementCode"`
	ContractCode             string    `json:"contractCode"`
	ValidFrom                string    `json:"validFrom"`
	ValidTo                  string    `json:"validTo"`
	InitialDays              string    `json:"initialDays"`
	PriceTRY                 string    `json:"priceTRY"`
	Notes                    string    `json:"notes"`
}

type customerDemoResult struct {
	TenantID               uuid.UUID `json:"tenantId"`
	ProgramID              uuid.UUID `json:"programId"`
	PlanID                 uuid.UUID `json:"planId"`
	PlanVersionID          uuid.UUID `json:"planVersionId"`
	ServiceDefinitionID    uuid.UUID `json:"serviceDefinitionId"`
	ProviderOrganizationID uuid.UUID `json:"providerOrganizationId"`
	ContractID             uuid.UUID `json:"contractId"`
	ContractVersionID      uuid.UUID `json:"contractVersionId"`
	ReadyPersonID          uuid.UUID `json:"readyPersonId"`
	ReadyEnrollmentID      uuid.UUID `json:"readyEnrollmentId"`
	CompletedPersonID      uuid.UUID `json:"completedPersonId"`
	CompletedEnrollmentID  uuid.UUID `json:"completedEnrollmentId"`
}

func readCustomerDemoProfile(path string) (customerDemoProfile, time.Time, time.Time, error) {
	var p customerDemoProfile
	b, err := os.ReadFile(path) // #nosec G304 G703 -- local operator explicitly selects the demo profile path; profile IDs and ownership are strictly checked.
	if err != nil {
		return p, time.Time{}, time.Time{}, err
	}
	if err = json.Unmarshal(b, &p); err != nil {
		return p, time.Time{}, time.Time{}, err
	}
	from, err := time.Parse("2006-01-02", p.ValidFrom)
	if err != nil {
		return p, from, time.Time{}, fmt.Errorf("validFrom: %w", err)
	}
	to, err := time.Parse("2006-01-02", p.ValidTo)
	if err != nil {
		return p, from, to, fmt.Errorf("validTo: %w", err)
	}
	if p.TenantCode != "DEMO_A" || p.ProgramID == uuid.Nil || p.PlanID == uuid.Nil ||
		p.PayerID == uuid.Nil || p.SponsorID == uuid.Nil || p.ProviderOrganizationCode == "" ||
		p.ProgramCode == "" || p.ProgramType == "" || p.PlanCode == "" || p.OriginalProgramName == "" || p.DemoProgramName == "" ||
		p.OriginalPlanName == "" || p.DemoPlanName == "" || p.ServiceCode == "" || p.EntitlementCode == "" || p.ContractCode == "" ||
		!strings.Contains(strings.ToUpper(p.Notes), "DEMO") || !from.Before(to) || !positiveDemoDecimal(p.InitialDays, "366") || !positiveDemoDecimal(p.PriceTRY, "1000000") {
		return p, from, to, fmt.Errorf("customer demo profile must explicitly identify DEMO_A, a positive bounded illustrative allowance and price, and DEMO notes")
	}
	return p, from, to, nil
}

func positiveDemoDecimal(value, ceiling string) bool {
	n, ok := new(big.Rat).SetString(value)
	if !ok {
		return false
	}
	max, _ := new(big.Rat).SetString(ceiling)
	return n.Sign() > 0 && n.Cmp(max) <= 0
}

func (s *seeder) customerDemo(ctx context.Context, path string) (customerDemoResult, error) {
	var out customerDemoResult
	if s.biz == nil || s.biz.contracts == nil || s.biz.providers == nil || s.biz.entitlements == nil {
		return out, fmt.Errorf("customer demo needs business services")
	}
	p, from, to, err := readCustomerDemoProfile(path)
	if err != nil {
		return out, err
	}
	tenant, err := sqlcgen.New(s.pool).GetTenantIDByCode(ctx, p.TenantCode)
	if err != nil {
		return out, err
	}
	out.TenantID, out.ProgramID, out.PlanID = tenant, p.ProgramID, p.PlanID
	maker, err := s.credentials.FindByUsername(ctx, "admin.a")
	if err != nil {
		return out, err
	}
	checker, err := s.credentials.FindByUsername(ctx, "reviewer.a")
	if err != nil {
		return out, err
	}
	if maker.ActorID == checker.ActorID {
		return out, fmt.Errorf("customer demo requires distinct maker and checker")
	}
	author := rcTenant(tenant, maker.ActorID, contractapp.PermissionRead, contractapp.PermissionManage)
	publisher := rcTenant(tenant, checker.ActorID, contractapp.PermissionRead, contractapp.PermissionPublish)
	program, err := s.benefits.GetProgram(ctx, author, p.ProgramID)
	if err != nil {
		return out, err
	}
	if program.Code != p.ProgramCode || program.PayerOrganizationID != p.PayerID || program.SponsorOrganizationID != p.SponsorID ||
		program.ProgramType != p.ProgramType || (program.Status != benefitdomain.ProgramDraft && program.Status != benefitdomain.ProgramActive) {
		return out, fmt.Errorf("customer demo refuses unexpected program identity, parties, type or status")
	}
	if program.Name != p.OriginalProgramName && program.Name != p.DemoProgramName {
		return out, fmt.Errorf("customer demo refuses unexpected program label")
	}
	plan, err := s.benefits.GetPlan(ctx, author, p.PlanID)
	if err != nil {
		return out, err
	}
	if plan.ProgramID != p.ProgramID || plan.Code != p.PlanCode || (plan.Status != benefitdomain.PlanDraft && plan.Status != benefitdomain.PlanActive) {
		return out, fmt.Errorf("customer demo refuses unexpected plan identity or status")
	}
	if plan.Name != p.OriginalPlanName && plan.Name != p.DemoPlanName {
		return out, fmt.Errorf("customer demo refuses unexpected plan label")
	}
	baseContractID, err := s.findContract(ctx, author, "DEMO_HEALTH")
	if err != nil {
		return out, err
	}
	if baseContractID == uuid.Nil {
		return out, fmt.Errorf("DEMO_HEALTH is needed to locate the existing demo hospital")
	}
	baseContract, err := s.biz.contracts.GetContract(ctx, author, baseContractID)
	if err != nil {
		return out, err
	}
	provider, err := s.biz.providers.GetProvider(ctx, author, baseContract.ProviderProfileID)
	if err != nil {
		return out, err
	}
	var providerOrgID uuid.UUID
	err = db.WithTenantTx(ctx, s.pool, db.TenantContext{TenantID: tenant}, func(ctx context.Context, tx pgx.Tx) error {
		var lookupErr error
		providerOrgID, lookupErr = sqlcgen.New(tx).FindTenantOrganizationByCode(ctx, sqlcgen.FindTenantOrganizationByCodeParams{TenantID: tenant, TenantCode: &p.ProviderOrganizationCode})
		return lookupErr
	})
	if err != nil {
		return out, err
	}
	if provider.TenantOrganizationID != providerOrgID || provider.ProviderType != "HOSPITAL" || provider.Status != "ACTIVE" {
		return out, fmt.Errorf("customer demo needs the specified active demo hospital")
	}
	out.ProviderOrganizationID = providerOrgID
	if err = s.validateProviderStaffGrant(ctx, tenant, provider.TenantOrganizationID); err != nil {
		return out, err
	}
	serviceID, err := s.customerDemoService(ctx, author, p)
	if err != nil {
		return out, err
	}
	out.ServiceDefinitionID = serviceID
	if err = s.customerDemoPriceGuard(ctx, tenant, p, provider.ID, serviceID, from, to); err != nil {
		return out, err
	}
	if err = s.customerDemoContract(ctx, author, publisher, p, provider.ID, serviceID, from, to, &out); err != nil {
		return out, err
	}
	if program.ValidFrom == nil && program.ValidTo == nil && program.Status == benefitdomain.ProgramDraft {
		program, err = s.benefits.UpdateProgram(ctx, author, p.ProgramID, benefitapp.ProgramPatch{ValidFrom: &from, ValidTo: &to, ExpectedVersion: program.RowVersion})
		if err != nil {
			return out, err
		}
	}
	if !sameDates(program.ValidFrom, &from) || !sameDates(program.ValidTo, &to) {
		return out, fmt.Errorf("program dates differ from demo profile")
	}
	if program.Name == p.OriginalProgramName {
		program, err = s.benefits.UpdateProgram(ctx, author, p.ProgramID, benefitapp.ProgramPatch{Name: &p.DemoProgramName, ExpectedVersion: program.RowVersion})
		if err != nil {
			return out, err
		}
	}
	if program.Status == benefitdomain.ProgramDraft {
		active := benefitdomain.ProgramActive
		program, err = s.benefits.UpdateProgram(ctx, author, p.ProgramID, benefitapp.ProgramPatch{Status: &active, ExpectedVersion: program.RowVersion})
		if err != nil {
			return out, err
		}
	}
	if err = s.customerDemoPlan(ctx, author, publisher, p, plan, serviceID, from, to, &out); err != nil {
		return out, err
	}
	configurer := rcTenant(tenant, maker.ActorID, "program.manage", "platform.tenant_settings.manage")
	if err = s.biz.health.ConfigureAdmissionService(ctx, configurer, p.ProgramID, p.ServiceCode); err != nil {
		return out, err
	}
	for i, person := range []struct{ first, last, tckn string }{{"Demo", "Hazır", "10000000214"}, {"Demo", "Tamamlanan", "10000000382"}} {
		id, err := s.customerDemoPerson(ctx, author, person.first, person.last, person.tckn)
		if err != nil {
			return out, err
		}
		enrollmentID, err := s.customerDemoEnrollment(ctx, tenant, maker.ActorID, id, p, from)
		if err != nil {
			return out, err
		}
		if err := s.verifyCustomerDemoBalance(ctx, tenant, id, enrollmentID, providerOrgID, serviceID, p, i == 0); err != nil {
			return out, err
		}
		if i == 0 {
			out.ReadyPersonID, out.ReadyEnrollmentID = id, enrollmentID
		} else {
			out.CompletedPersonID, out.CompletedEnrollmentID = id, enrollmentID
		}
	}
	return out, nil
}

func (s *seeder) customerDemoPerson(ctx context.Context, rc identity.RequestContext, first, last, tckn string) (uuid.UUID, error) {
	page, err := s.party.List(ctx, rc, partyapp.ListFilter{Query: last, Limit: 50})
	if err != nil {
		return uuid.Nil, err
	}
	want := first + " " + last
	var id uuid.UUID
	for _, item := range page.Items {
		if item.DisplayName == want {
			if id != uuid.Nil {
				return uuid.Nil, fmt.Errorf("duplicate synthetic demo person %s", want)
			}
			id = item.ID
		}
	}
	if id == uuid.Nil {
		return s.ensurePerson(ctx, rc, first, last, tckn)
	}
	person, err := s.party.Get(ctx, rc, id)
	if err != nil {
		return uuid.Nil, err
	}
	if person.FirstName != first || person.LastName != last || person.Status != "ACTIVE" || person.MergedIntoID != nil || len(person.Identifiers) != 1 ||
		person.Identifiers[0].Type != "TCKN" || !person.Identifiers[0].Primary {
		return uuid.Nil, fmt.Errorf("synthetic demo person identity drifted")
	}
	found, err := s.party.SearchByIdentifier(ctx, rcTenant(rc.TenantID, rc.Principal.ActorID, "member.identifier.search"),
		partyapp.SearchInput{Type: partydomain.TypeTCKN, Value: tckn})
	if errors.Is(err, partyapp.ErrPersonNotFound) {
		return uuid.Nil, fmt.Errorf("synthetic demo identifier missing")
	}
	if err != nil {
		return uuid.Nil, err
	}
	if found.ID != id {
		return uuid.Nil, fmt.Errorf("synthetic demo identifier belongs to another person")
	}
	return id, nil
}

func (s *seeder) customerDemoService(ctx context.Context, rc identity.RequestContext, p customerDemoProfile) (uuid.UUID, error) {
	categories, err := s.catalog.ListCategories(ctx, rc, catalogapp.ListFilter{Query: "HEALTH_ROOT", Limit: 50})
	if err != nil {
		return uuid.Nil, err
	}
	var categoryID uuid.UUID
	for _, c := range categories.Items {
		if c.Code == "HEALTH_ROOT" && c.Domain == "HEALTH" && c.Active {
			categoryID = c.ID
		}
	}
	if categoryID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("active HEALTH_ROOT category is required")
	}
	defs, err := s.catalog.ListDefinitions(ctx, rc, catalogapp.ListFilter{Query: p.ServiceCode, Limit: 50})
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	for _, d := range defs.Items {
		if d.Code == p.ServiceCode {
			if id != uuid.Nil {
				return uuid.Nil, fmt.Errorf("duplicate demo service")
			}
			id = d.ID
		}
	}
	if id == uuid.Nil {
		d, err := s.catalog.CreateDefinition(ctx, rc, catalogdomain.NewDefinition{CategoryID: categoryID.String(), Code: p.ServiceCode,
			Name: "DEMO / Temsili yatış günü", Description: p.Notes, FulfillmentMode: "DIRECT", DefaultUnitType: "NIGHT", RequiresProvider: true, Active: true})
		if err != nil {
			return uuid.Nil, err
		}
		id = d.ID
	}
	d, err := s.catalog.GetDefinition(ctx, rc, id)
	if err != nil {
		return uuid.Nil, err
	}
	if d.CategoryID != categoryID || d.Domain != "HEALTH" || d.FulfillmentMode != "DIRECT" || d.DefaultUnitType != "NIGHT" || !d.RequiresProvider || !d.Active || d.Code != p.ServiceCode {
		return uuid.Nil, fmt.Errorf("demo service definition drifted")
	}
	return id, nil
}

func (s *seeder) customerDemoPriceGuard(ctx context.Context, tenant uuid.UUID, p customerDemoProfile, profileID, serviceID uuid.UUID, from, to time.Time) error {
	return db.WithTenantTx(ctx, s.pool, db.TenantContext{TenantID: tenant}, func(ctx context.Context, tx pgx.Tx) error {
		count, err := sqlcgen.New(tx).CountCustomerDemoCompetingPrices(ctx, sqlcgen.CountCustomerDemoCompetingPricesParams{
			TenantID: tenant, ProviderProfileID: profileID, ContractCode: p.ContractCode,
			ServiceDefinitionID: uuid.NullUUID{UUID: serviceID, Valid: true},
			ValidFrom:           pgtype.Date{Time: from, Valid: true}, ValidTo: pgtype.Date{Time: to, Valid: true},
		})
		if err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("another active published tariff prices the exact demo service at this hospital")
		}
		return nil
	})
}

func (s *seeder) customerDemoContract(ctx context.Context, author, publisher identity.RequestContext, p customerDemoProfile, profileID, serviceID uuid.UUID, from, to time.Time, out *customerDemoResult) error {
	id, err := s.findContract(ctx, author, p.ContractCode)
	if err != nil {
		return err
	}
	if id == uuid.Nil {
		c, err := s.biz.contracts.CreateContract(ctx, author, contractdomain.NewContract{Code: p.ContractCode, Name: "DEMO / Temsili yatış sözleşmesi",
			PayerOrganizationID: p.PayerID.String(), SponsorOrganizationID: p.SponsorID.String(), ProviderProfileID: profileID.String(), DomainCode: "HEALTH"})
		if err != nil {
			return err
		}
		id = c.ID
	}
	c, err := s.biz.contracts.GetContract(ctx, author, id)
	if err != nil {
		return err
	}
	if c.Code != p.ContractCode || c.Name != "DEMO / Temsili yatış sözleşmesi" || c.PayerOrganizationID != p.PayerID || c.ProviderProfileID != profileID ||
		c.SponsorOrganizationID == nil || *c.SponsorOrganizationID != p.SponsorID || c.DomainCode != "HEALTH" {
		return fmt.Errorf("demo contract identity or parties drifted")
	}
	out.ContractID = id
	versions, err := s.biz.contracts.ListVersions(ctx, author, id)
	if err != nil {
		return err
	}
	if len(versions) > 1 {
		return fmt.Errorf("demo contract has multiple versions")
	}
	var view contractapp.VersionView
	if len(versions) == 0 {
		view, err = s.biz.contracts.CreateVersion(ctx, author, id, contractapp.NewVersionInput{ValidFrom: &from, ValidTo: &to, CurrencyCode: "TRY"})
	} else {
		view, err = s.biz.contracts.GetVersion(ctx, author, versions[0].ID)
	}
	if err != nil {
		return err
	}
	v := view.Version
	if !sameDates(v.ValidFrom, &from) || !sameDates(v.ValidTo, &to) || v.CurrencyCode != "TRY" {
		return fmt.Errorf("demo contract window/currency drifted")
	}
	if v.Status == contractdomain.VersionDraft {
		lists, err := s.biz.contracts.ReplacePriceLists(ctx, author, v.ID, []contractdomain.PriceListInput{{Code: "DEMO", Name: "DEMO / Temsili tarife", Priority: 100}}, v.RowVersion)
		if err != nil {
			return err
		}
		if len(lists.Items) != 1 {
			return fmt.Errorf("demo tariff list missing")
		}
		_, err = s.biz.contracts.ReplacePriceItems(ctx, author, lists.Items[0].ID, []contractdomain.PriceItemInput{{ServiceDefinitionID: serviceID.String(),
			UnitType: "NIGHT", PricingMethod: "UNIT", Amount: p.PriceTRY, MemberShareMethod: "NONE", ValidFrom: from}}, lists.Items[0].RowVersion)
		if err != nil {
			return err
		}
		view, err = s.biz.contracts.GetVersion(ctx, author, v.ID)
		if err != nil {
			return err
		}
		term, err := s.biz.contracts.PutPaymentTerm(ctx, author, v.ID, contractdomain.PaymentTermInput{DueDays: 30, SettlementMethod: "BANK_TRANSFER", TaxBehaviour: "EXCLUSIVE", VatRate: "20"}, view.Version.RowVersion)
		if err != nil {
			return err
		}
		submitted, err := s.biz.contracts.SubmitVersion(ctx, author, v.ID, nil, term.RowVersion)
		if err != nil {
			return err
		}
		view, err = s.biz.contracts.PublishVersion(ctx, publisher, v.ID, nil, submitted.Version.RowVersion)
		if err != nil {
			return err
		}
		v = view.Version
	}
	if v.Status != contractdomain.VersionPublished {
		return fmt.Errorf("demo tariff is not published")
	}
	view, err = s.biz.contracts.GetVersion(ctx, author, v.ID)
	if err != nil {
		return err
	}
	if len(view.PriceLists) != 1 || view.PriceLists[0].Code != "DEMO" || view.PriceLists[0].Name != "DEMO / Temsili tarife" ||
		view.PriceLists[0].Priority != 100 || view.PriceLists[0].ItemCount != 1 || view.PriceLists[0].SeasonFrom != nil ||
		view.PriceLists[0].SeasonTo != nil || view.PriceLists[0].WeekdayMask != nil {
		return fmt.Errorf("demo tariff list drifted")
	}
	items, err := s.biz.contracts.ListPriceItems(ctx, author, view.PriceLists[0].ID, "", 10)
	if err != nil {
		return err
	}
	if len(items.Items) != 1 || items.Items[0].ServiceDefinitionID == nil || *items.Items[0].ServiceDefinitionID != serviceID ||
		items.Items[0].UnitType != "NIGHT" || items.Items[0].PricingMethod != "UNIT" || !decimalIs(items.Items[0].Amount, p.PriceTRY) ||
		items.Items[0].MemberShareMethod != "NONE" || items.Items[0].MemberShareAmount != "" || items.Items[0].MemberSharePercent != "" ||
		items.Items[0].Priority != 100 || items.Items[0].LocationID != nil || items.Items[0].ServiceCategoryID != nil ||
		items.Items[0].PackageDefinitionID != nil || !items.Items[0].ValidFrom.Equal(from) || items.Items[0].ValidTo != nil {
		return fmt.Errorf("demo tariff item drifted")
	}
	if c.Status == contractdomain.StatusDraft {
		active := contractdomain.StatusActive
		_, err = s.biz.contracts.UpdateContract(ctx, author, id, contractdomain.ContractPatch{Status: &active, ExpectedVersion: c.RowVersion})
		if err != nil {
			return err
		}
	} else if c.Status != contractdomain.StatusActive {
		return fmt.Errorf("demo contract status drifted")
	}
	out.ContractVersionID = v.ID
	return nil
}

func (s *seeder) customerDemoPlan(ctx context.Context, author, publisher identity.RequestContext, p customerDemoProfile, plan benefitapp.Plan, serviceID uuid.UUID, from, to time.Time, out *customerDemoResult) error {
	if plan.Name == p.OriginalPlanName {
		var err error
		plan, err = s.benefits.UpdatePlan(ctx, author, plan.ID, benefitapp.PlanPatch{Name: &p.DemoPlanName, ExpectedVersion: plan.RowVersion})
		if err != nil {
			return err
		}
	}
	versions, err := s.benefits.ListPlanVersions(ctx, author, p.PlanID)
	if err != nil {
		return err
	}
	if len(versions) > 1 {
		return fmt.Errorf("demo plan has multiple versions")
	}
	var v benefitapp.PlanVersion
	if len(versions) == 0 {
		v, err = s.benefits.CreatePlanVersion(ctx, author, p.PlanID, benefitapp.NewPlanVersionInput{ValidFrom: &from, ValidTo: &to, Notes: &p.Notes})
	} else {
		v, err = s.benefits.GetPlanVersion(ctx, author, versions[0].ID)
	}
	if err != nil {
		return err
	}
	if !sameDates(v.ValidFrom, &from) || !sameDates(v.ValidTo, &to) || v.Notes == nil || *v.Notes != p.Notes {
		return fmt.Errorf("demo plan version window/notes drifted")
	}
	if v.Status == benefitdomain.VersionDraft {
		v, err = s.benefits.ReplaceDefinitions(ctx, author, v.ID, []benefitdomain.EntitlementDefinition{{Code: p.EntitlementCode,
			Name: "DEMO / Temsili yatış günü", UnitType: "NIGHT", PeriodType: "CALENDAR_YEAR", InitialQuantity: p.InitialDays}}, v.RowVersion)
		if err != nil {
			return err
		}
		_, err = s.benefits.ReplaceMappings(ctx, author, v.ID, []benefitapp.MappingInput{{ServiceDefinitionID: serviceID, EntitlementCode: p.EntitlementCode, UnitFactor: "1"}}, v.RowVersion)
		if err != nil {
			return err
		}
		v, err = s.benefits.GetPlanVersion(ctx, author, v.ID)
		if err != nil {
			return err
		}
		v, err = s.benefits.SubmitPlanVersion(ctx, author, v.ID, nil, v.RowVersion)
		if err != nil {
			return err
		}
	}
	if v.Status == benefitdomain.VersionUnderReview {
		v, err = s.benefits.PublishPlanVersion(ctx, publisher, v.ID, nil, v.RowVersion)
		if err != nil {
			return err
		}
	}
	if v.Status != benefitdomain.VersionPublished || len(v.Definitions) != 1 || v.Definitions[0].Spec.Code != p.EntitlementCode ||
		!decimalIs(v.Definitions[0].Spec.InitialQuantity, p.InitialDays) || v.Definitions[0].Spec.UnitType != "NIGHT" {
		return fmt.Errorf("published demo entitlement drifted")
	}
	mappings, err := s.benefits.ListMappings(ctx, author, v.ID)
	if err != nil {
		return err
	}
	if len(mappings) != 1 || mappings[0].ServiceDefinitionID != serviceID || mappings[0].EntitlementCode != p.EntitlementCode || !decimalIs(mappings[0].UnitFactor, "1") {
		return fmt.Errorf("demo service mapping drifted")
	}
	if plan.Status == benefitdomain.PlanDraft {
		active := benefitdomain.PlanActive
		_, err = s.benefits.UpdatePlan(ctx, author, plan.ID, benefitapp.PlanPatch{Status: &active, ExpectedVersion: plan.RowVersion})
		if err != nil {
			return err
		}
	} else if plan.Status != benefitdomain.PlanActive {
		return fmt.Errorf("demo plan status drifted")
	}
	out.PlanVersionID = v.ID
	return nil
}

func (s *seeder) customerDemoEnrollment(ctx context.Context, tenant, actor, person uuid.UUID, p customerDemoProfile, from time.Time) (uuid.UUID, error) {
	rc := rcTenant(tenant, actor)
	memberships, err := s.party.ListMemberships(ctx, rc, person)
	if err != nil {
		return uuid.Nil, err
	}
	var membershipID uuid.UUID
	for _, m := range memberships {
		if m.SponsorOrganizationID == p.SponsorID {
			if membershipID != uuid.Nil || m.PersonID != person || m.MembershipType != "EMPLOYEE" || m.Status != "ACTIVE" ||
				m.ValidFrom.After(from) || (m.ValidTo != nil && !m.ValidTo.After(from)) {
				return uuid.Nil, fmt.Errorf("demo sponsor membership drifted")
			}
			membershipID = m.ID
		}
	}
	if membershipID == uuid.Nil {
		m, err := s.party.CreateMembership(ctx, rc, person, partyapp.NewMembershipInput{SponsorOrganizationID: p.SponsorID,
			MembershipType: "EMPLOYEE", Status: "ACTIVE", ValidFrom: from})
		if err != nil {
			return uuid.Nil, err
		}
		membershipID = m.ID
	}
	enrollments, err := s.benefits.ListPersonEnrollments(ctx, rc, person)
	if err != nil {
		return uuid.Nil, err
	}
	var enrollmentID uuid.UUID
	for _, e := range enrollments {
		if e.PlanID == p.PlanID {
			if enrollmentID != uuid.Nil {
				return uuid.Nil, fmt.Errorf("duplicate demo enrollment")
			}
			if e.PersonID != person || e.SponsorMembershipID != membershipID || e.ProgramID != p.ProgramID || e.Status != "ACTIVE" ||
				e.ValidFrom.After(from) || (e.ValidTo != nil && !e.ValidTo.After(from)) {
				return uuid.Nil, fmt.Errorf("demo enrollment drifted")
			}
			enrollmentID = e.ID
		}
	}
	if enrollmentID == uuid.Nil {
		e, err := s.benefits.CreateEnrollment(ctx, rc, person, benefitapp.NewEnrollmentInput{SponsorMembershipID: membershipID,
			PlanID: p.PlanID, Status: "ACTIVE", ValidFrom: from})
		if err != nil {
			return uuid.Nil, err
		}
		enrollmentID = e.ID
	}
	if err := s.openEntitlementAccounts(ctx, tenant, enrollmentID, "customer demo entitlement"); err != nil {
		return uuid.Nil, err
	}
	return enrollmentID, nil
}

// A rerun may inspect the completed example after the walkthrough, but never replenishes
// either wallet. The ready example must remain pristine for a live presentation.
func (s *seeder) verifyCustomerDemoBalance(ctx context.Context, tenant, person, enrollment, providerOrgID, serviceID uuid.UUID, p customerDemoProfile, ready bool) error {
	return db.WithTenantTx(ctx, s.pool, db.TenantContext{TenantID: tenant}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := sqlcgen.New(tx).ListCustomerDemoCurrentBalances(ctx, sqlcgen.ListCustomerDemoCurrentBalancesParams{
			TenantID: tenant, EnrollmentID: enrollment, EntitlementCode: p.EntitlementCode,
		})
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].Status != "OPEN" || !decimalIs(rows[0].TotalGranted, p.InitialDays) || !decimalIs(rows[0].ExpiredQuantity, "0") {
			return fmt.Errorf("demo entitlement account missing or drifted")
		}
		balance := rows[0]
		if decimalIs(balance.AvailableQuantity, p.InitialDays) && decimalIs(balance.ReservedQuantity, "0") && decimalIs(balance.ConsumedQuantity, "0") {
			return nil
		}
		if ready {
			return fmt.Errorf("ready demo member's entitlement was used")
		}
		total, _ := new(big.Rat).SetString(p.InitialDays)
		wantAvailable := new(big.Rat).Sub(total, big.NewRat(2, 1))
		reservedStage := decimalIs(balance.ReservedQuantity, "2") && decimalIs(balance.ConsumedQuantity, "0")
		consumedStage := decimalIs(balance.ReservedQuantity, "0") && decimalIs(balance.ConsumedQuantity, "2")
		if !decimalIs(balance.AvailableQuantity, wantAvailable.RatString()) || (!reservedStage && !consumedStage) {
			return fmt.Errorf("completed demo member has unexpected entitlement movement")
		}
		proof, err := sqlcgen.New(tx).GetCustomerDemoCompletedProof(ctx, sqlcgen.GetCustomerDemoCompletedProofParams{
			TenantID: tenant, PersonID: person, EnrollmentID: enrollment, ProgramID: p.ProgramID,
			ProviderOrganizationID: providerOrgID, ServiceDefinitionID: serviceID, AccountID: balance.AccountID,
		})
		if err != nil {
			return err
		}
		if len(proof) != 1 ||
			(reservedStage && (!decimalIs(proof[0].AuthorizationConsumed, "0") || !decimalIs(proof[0].ReservationConsumed, "0") || !decimalIs(proof[0].ReservationOutstanding, "2"))) ||
			(consumedStage && (!decimalIs(proof[0].AuthorizationConsumed, "2") || !decimalIs(proof[0].ReservationConsumed, "2") || !decimalIs(proof[0].ReservationOutstanding, "0"))) {
			return fmt.Errorf("completed demo balance lacks exact stay/authorization/account provenance")
		}
		return nil
	})
}
