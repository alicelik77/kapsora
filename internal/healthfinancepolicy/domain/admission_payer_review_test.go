package domain

import (
	"testing"

	"github.com/google/uuid"
)

func TestAdmissionPayerReviewTwoPayersSameTenantAndFieldInheritance(t *testing.T) {
	tenant, payerA, payerB, payerC := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	content := func(key Key, scope Scope, payer uuid.UUID, value, from, to string) Record {
		return Record{TenantID: tenant, ContentVersionID: uuid.New(), Key: key, Scope: scope,
			PayerID: payer, Value: value, From: from, To: to}
	}
	schedule := Schedule{TenantID: tenant, RevisionID: uuid.New(), Records: []Record{
		content(BackdateDays, Tenant, uuid.Nil, "3", "0001-01-01", ""),
		content(FutureDays, Tenant, uuid.Nil, "30", "0001-01-01", ""),
		content(BackdateDays, Payer, payerA, "0", "2026-10-01", "2026-10-15"),
		content(BackdateDays, Payer, payerA, "1", "2026-10-15", ""),
		content(BackdateDays, Payer, payerB, "5", "2026-10-01", ""),
		content(FutureDays, Payer, payerB, "10", "2026-10-01", ""),
	}}
	for _, tc := range []struct {
		name                   string
		payer                  uuid.UUID
		day                    string
		backdate, future       int
		backScope, futureScope Scope
	}{
		{"payer A before override", payerA, "2026-09-30", 3, 30, Tenant, Tenant},
		{"payer A override", payerA, "2026-10-14", 0, 30, Payer, Tenant},
		{"payer A exclusive boundary", payerA, "2026-10-15", 1, 30, Payer, Tenant},
		{"payer B same day", payerB, "2026-10-14", 5, 10, Payer, Payer},
		{"third payer inherits tenant", payerC, "2026-10-14", 3, 30, Tenant, Tenant},
		{"no payer context", uuid.Nil, "2026-10-14", 3, 30, Tenant, Tenant},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := schedule.Resolve(Context{TenantID: tenant, PayerID: tc.payer, BusinessDate: tc.day}, BackdateDays, FutureDays)
			if err != nil {
				t.Fatal(err)
			}
			if got[0].Value.Integer != tc.backdate || got[1].Value.Integer != tc.future ||
				got[0].Provenance.Scope != tc.backScope || got[1].Provenance.Scope != tc.futureScope {
				t.Fatalf("backdate=%+v future=%+v", got[0], got[1])
			}
			for _, decision := range got {
				if decision.Provenance.ScheduleRevisionID != schedule.RevisionID ||
					decision.Provenance.PayerID != tc.payer || decision.Provenance.BusinessDate != tc.day {
					t.Fatalf("incomplete provenance: %+v", decision.Provenance)
				}
			}
		})
	}
	if _, err := schedule.Resolve(Context{TenantID: uuid.New(), PayerID: payerA, BusinessDate: "2026-10-14"}, BackdateDays); err == nil {
		t.Fatal("cross-tenant context accepted")
	}
	defaults := Schedule{TenantID: tenant, RevisionID: uuid.New(), Records: []Record{
		content(BackdateDays, Payer, payerA, "0", "2026-10-01", ""),
	}}
	got, err := defaults.Resolve(Context{TenantID: tenant, PayerID: payerC, BusinessDate: "2026-10-14"}, BackdateDays, FutureDays)
	if err != nil || got[0].Value.Integer != 3 || got[1].Value.Integer != 30 ||
		got[0].Provenance.Scope != Default || got[1].Provenance.Scope != Default {
		t.Fatalf("absent tenant rows should use application defaults: %+v %v", got, err)
	}
	schedule.Records[3].Value = "3651"
	if _, err := schedule.Resolve(Context{TenantID: tenant, PayerID: payerA, BusinessDate: "2026-10-15"}, BackdateDays); err == nil {
		t.Fatal("invalid applicable payer content inherited tenant value")
	}
}
