package healthhttp_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	healthhttp "github.com/celikbros/kapsora/internal/health/transport/http"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestReportDetailSchemaCreateActivateAndAuthority(t *testing.T) {
	s := newServer(t)
	s.svc.WithAdmissionConfigAuthority(admissionHTTPAuthority{})
	checker := s.h.CreateActor("report-schema-checker", "Report Schema Checker")
	h := healthhttp.NewHandler(s.svc, &denyRecorder{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actor := s.actor
			if r.Header.Get("X-Test-Checker") == "true" {
				actor = checker
			}
			rc := identity.RequestContext{TenantID: s.tenant, MembershipID: s.membership, App: identity.AppBackoffice,
				Principal: identity.Principal{ActorID: actor}, StepUpValid: r.Header.Get("X-Test-Step-Up") != "false",
				Permissions: map[string]struct{}{}, PermissionScopes: map[string][]identity.Scope{}}
			for _, p := range strings.Split(r.Header.Get(permsHeader), ",") {
				if p != "" {
					rc.Permissions[p] = struct{}{}
					rc.PermissionScopes[p] = []identity.Scope{{Type: "TENANT"}}
				}
			}
			if r.Header.Get("X-Test-App") == "provider" {
				rc.App = identity.AppProvider
			}
			next.ServeHTTP(w, r.WithContext(identity.WithRequestContext(r.Context(), rc)))
		})
	})
	router.Route("/api/v1", func(r chi.Router) { h.ReportDetailSchemaRoutes(r, nil) })
	do := func(method, path, grants, body string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		reader := bytes.NewBufferString(body)
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set(permsHeader, grants)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	path := "/api/v1/medical-report-detail-schemas"
	grants := "program.manage,platform.tenant_settings.manage"
	body := `{"reportType":"IVF","reportSubtype":"FERTILITY","schemaVersion":"LOCAL_V1",
      "allowedDetailKeys":["attemptCount","sharedChild","selectedServiceDefinitionId"],
      "allowedServiceDefinitionIds":["` + s.definition.String() + `"],"preparationTypes":["SPECIALIST"],
      "sourceRef":"synthetic test configuration","effectiveFrom":"2026-01-01"}`
	if rec := do(http.MethodPost, path, "program.manage", body); rec.Code != 403 {
		t.Fatalf("missing grant=%d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, path, grants, body, "X-Test-App", "provider"); rec.Code != 403 {
		t.Fatalf("provider create=%d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, path, grants, body, "X-Test-Step-Up", "false"); rec.Code != 403 {
		t.Fatalf("no stepup=%d %s", rec.Code, rec.Body.String())
	}
	created := do(http.MethodPost, path, grants, body)
	if created.Code != 201 {
		t.Fatalf("create=%d %s", created.Code, created.Body.String())
	}
	row := decode[struct {
		Id     string `json:"id"`
		Status string `json:"status"`
	}](t, created)
	if row.Status != "DRAFT" {
		t.Fatalf("created status=%s", row.Status)
	}
	activatePath := path + "/" + row.Id + "/activate"
	if rec := do(http.MethodPost, activatePath, grants, "", "If-Match", created.Header().Get("ETag")); rec.Code != 412 {
		t.Fatalf("same actor activated=%d %s", rec.Code, rec.Body.String())
	}
	activated := do(http.MethodPost, activatePath, grants, "", "If-Match", created.Header().Get("ETag"), "X-Test-Checker", "true")
	if activated.Code != 200 {
		t.Fatalf("checker activate=%d %s", activated.Code, activated.Body.String())
	}
	if rec := do(http.MethodPost, activatePath, grants, "", "If-Match", created.Header().Get("ETag"), "X-Test-Checker", "true"); rec.Code != 412 {
		t.Fatalf("stale activate=%d %s", rec.Code, rec.Body.String())
	}
	read := do(http.MethodGet, path, "health.medical_report.manage", "")
	if read.Code != 200 || !strings.Contains(read.Body.String(), "LOCAL_V1") {
		t.Fatalf("provider read=%d %s", read.Code, read.Body.String())
	}
	if rec := do(http.MethodGet, path+"?includeInactive=true", "health.medical_report.manage", ""); rec.Code != 403 {
		t.Fatalf("provider inactive read=%d %s", rec.Code, rec.Body.String())
	}
	ctx, cancel := s.h.Ctx()
	defer cancel()
	if _, err := s.h.Admin.Exec(ctx, `UPDATE health.medical_report_detail_schema SET source_ref='rewritten' WHERE tenant_id=$1 AND id=$2`, s.tenant, row.Id); err == nil {
		t.Fatal("active schema content mutated")
	}
}
