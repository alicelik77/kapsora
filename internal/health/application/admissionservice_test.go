package application

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/identity"
)

func TestAdmissionServiceConfigurationParserFailsClosed(t *testing.T) {
	id := uuid.New().String()
	valid := []byte(`{"programs":{"` + id + `":"PILOT_DEMO_DAY"}}`)
	cfg, err := parseAdmissionServiceConfiguration(valid)
	if err != nil || cfg.Programs[id] != "PILOT_DEMO_DAY" {
		t.Fatalf("valid config: %v", err)
	}
	reportRequired := []byte(`{"programs":{},"reportAdmissionRequiredPrograms":{"` + id + `":true}}`)
	cfg, err = parseAdmissionServiceConfiguration(reportRequired)
	if err != nil || !cfg.ReportAdmissionRequiredPrograms[id] {
		t.Fatalf("report requirement config: %v", err)
	}
	for _, raw := range [][]byte{
		[]byte(`null`), []byte(`[]`), []byte(`{}`), []byte(`{"programs":null}`),
		[]byte(`{"programs":{},"unexpected":true}`), []byte(`{"programs":{"not-a-uuid":"PILOT_DEMO_DAY"}}`),
		[]byte(`{"programs":{},"programs":{}}`), []byte(`{"programs":{"` + id + `":"FIRST_DAY","` + id + `":"SECOND_DAY"}}`),
		[]byte(`{"programs":{"` + id + `":"../../OTHER"}}`), []byte(`{"programs":{}} true`),
		[]byte(`{"programs":{},"reportAdmissionRequiredPrograms":{"bad-id":true}}`),
		[]byte(`{"programs":{},"reportAdmissionRequiredPrograms":{"` + id + `":false}}`),
		[]byte(`{"programs":{},"reportAdmissionRequiredPrograms":{"` + id + `":true,"` + id + `":true}}`),
	} {
		if _, err := parseAdmissionServiceConfiguration(raw); !errors.Is(err, ErrAdmissionServiceConfiguration) {
			t.Fatalf("accepted malformed setting %s: %v", raw, err)
		}
	}
}

func TestConfigureAdmissionServiceChecksBothTenantPermissionsBeforeStorage(t *testing.T) {
	svc := &Service{}
	rc := identity.RequestContext{TenantID: uuid.New(), Principal: identity.Principal{ActorID: uuid.New()}, Permissions: map[string]struct{}{"program.manage": {}}}
	if err := svc.ConfigureAdmissionService(context.Background(), rc, uuid.New(), "PILOT_DAY"); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("expected setting permission denial, got %v", err)
	}
	rc.Permissions = map[string]struct{}{"platform.tenant_settings.manage": {}}
	if err := svc.ConfigureAdmissionService(context.Background(), rc, uuid.New(), "PILOT_DAY"); !errors.Is(err, identity.ErrPermissionDenied) {
		t.Fatalf("expected program permission denial, got %v", err)
	}
}
