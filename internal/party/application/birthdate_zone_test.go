package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/party/application"
	"github.com/celikbros/kapsora/internal/party/domain"
	partypg "github.com/celikbros/kapsora/internal/party/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

// "Not in the future" is counted on the tenant's calendar. At 21:30 UTC on 10 December it
// is 00:30 on 11 December in Istanbul, so a child born on the 11th may be registered there,
// while a tenant counting in UTC is still on the 10th and refuses it.
func TestBirthDateIsJudgedOnTheTenantCalendarDay(t *testing.T) {
	f := newFixture(t)
	cursors, err := httpx.NewCursorCodec([]byte("fedcba9876543210fedcba9876543210"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, time.December, 10, 21, 30, 0, 0, time.UTC)
	svc, err := application.New(application.Deps{
		Pool: f.h.App, Repo: partypg.New(), Cipher: f.keys, Index: f.keys, Audit: auditpg.New(),
		Cursors: cursors, Now: func() time.Time { return at },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	day := func(d int) *time.Time {
		v := time.Date(2026, time.December, d, 0, 0, 0, 0, time.UTC)
		return &v
	}
	birthDateRefused := func(err error) bool {
		var ve *domain.ValidationError
		if !errors.As(err, &ve) {
			return false
		}
		for _, field := range ve.Fields {
			if field.Field == "birthDate" && field.Code == "RANGE" {
				return true
			}
		}
		return false
	}

	istanbul := f.rc(f.tenantA)
	istanbul.TimeZone = "Europe/Istanbul"
	person, err := svc.Create(ctx, istanbul, domain.NewPerson{FirstName: "Yeni", LastName: "Doğan", BirthDate: day(11)})
	if err != nil {
		t.Fatalf("Istanbul, 2026-12-11 at 00:30 local: %v", err)
	}
	if person.BirthDate == nil || person.BirthDate.Format(time.DateOnly) != "2026-12-11" {
		t.Fatalf("stored birth date = %v, want 2026-12-11", person.BirthDate)
	}
	if _, err := svc.Create(ctx, istanbul, domain.NewPerson{FirstName: "Yarın", LastName: "Doğan", BirthDate: day(12)}); !birthDateRefused(err) {
		t.Fatalf("Istanbul, 2026-12-12 at 00:30 local: err = %v, want birthDate RANGE", err)
	}
	patch := domain.PersonPatch{BirthDate: day(12), ExpectedVersion: person.RowVersion}
	if _, err := svc.Update(ctx, istanbul, person.ID, patch); !birthDateRefused(err) {
		t.Fatalf("Istanbul patch to 2026-12-12: err = %v, want birthDate RANGE", err)
	}

	utc := f.rc(f.tenantA)
	utc.TimeZone = "UTC"
	if _, err := svc.Create(ctx, utc, domain.NewPerson{FirstName: "Yeni", LastName: "Doğan", BirthDate: day(11)}); !birthDateRefused(err) {
		t.Fatalf("UTC, 2026-12-11 at 21:30 on 2026-12-10: err = %v, want birthDate RANGE", err)
	}
	if _, err := svc.Update(ctx, utc, person.ID, domain.PersonPatch{BirthDate: day(11), ExpectedVersion: person.RowVersion}); !birthDateRefused(err) {
		t.Fatalf("UTC patch to 2026-12-11: err = %v, want birthDate RANGE", err)
	}
}
