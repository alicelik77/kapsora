package healthhttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	healthhttp "github.com/celikbros/kapsora/internal/health/transport/http"
	"github.com/celikbros/kapsora/internal/identity"
)

type admissionHTTPAuthority struct{}

func (admissionHTTPAuthority) CheckTx(_ context.Context, _ pgx.Tx, _ identity.RequestContext, _ bool) error {
	return nil
}

func TestAdmissionConfigHTTPAuthorityVersionAndStoredReplayGate(t *testing.T) {
	s := newServer(t)
	s.svc.WithAdmissionConfigAuthority(admissionHTTPAuthority{})
	var category uuid.UUID
	ctx, cancel := s.h.Ctx()
	defer cancel()
	if err := s.h.Admin.QueryRow(ctx, `SELECT id FROM catalog.service_category WHERE tenant_id=$1 AND code='HEALTH_ROOT'`, s.tenant).Scan(&category); err != nil {
		t.Fatal(err)
	}
	s.h.AdminExec(`INSERT INTO catalog.service_definition
		(tenant_id,category_id,code,name,fulfillment_mode,default_unit_type,requires_provider)
		VALUES ($1,$2,'HTTP_ADMISSION_NIGHT','HTTP admission night','DIRECT','NIGHT',true)`, s.tenant, category)
	h := healthhttp.NewHandler(s.svc, &denyRecorder{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rc := identity.RequestContext{
				TenantID: s.tenant, MembershipID: s.membership, App: identity.AppBackoffice,
				Principal: identity.Principal{ActorID: s.actor}, StepUpValid: r.Header.Get("X-Test-Step-Up") != "false",
				Permissions: map[string]struct{}{}, PermissionScopes: map[string][]identity.Scope{},
			}
			for _, p := range strings.Split(r.Header.Get(permsHeader), ",") {
				if p == "" {
					continue
				}
				rc.Permissions[p] = struct{}{}
				rc.PermissionScopes[p] = []identity.Scope{{Type: "TENANT"}}
			}
			if r.Header.Get("X-Test-App") == "provider" {
				rc.App = identity.AppProvider
			}
			next.ServeHTTP(w, r.WithContext(identity.WithRequestContext(r.Context(), rc)))
		})
	})
	router.Route("/api/v1/admin/programs", func(r chi.Router) { h.AdmissionConfigRoutes(r, nil) })
	path := "/api/v1/admin/programs/" + s.program.String() + "/admission-service"
	do := func(method, permissions, code, etag string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		var body io.Reader
		if method == http.MethodPut {
			body = bytes.NewBufferString(`{"serviceCode":"` + code + `","requireReportAdmissionDate":true}`)
		}
		req := httptest.NewRequest(method, path, body)
		req.Header.Set(permsHeader, permissions)
		req.Header.Set("If-Match", etag)
		req.Header.Set("Idempotency-Key", "admission-config-http-test-key")
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	grants := "program.manage,platform.tenant_settings.manage"
	if rec := do(http.MethodGet, "program.manage", "", ""); rec.Code != 403 {
		t.Fatalf("missing settings grant: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodGet, grants, "", "", "X-Test-App", "provider"); rec.Code != 403 {
		t.Fatalf("wrong app: %d %s", rec.Code, rec.Body.String())
	}
	read := do(http.MethodGet, grants, "", "")
	if read.Code != 200 || read.Header().Get("ETag") == "" {
		t.Fatalf("read: %d %s", read.Code, read.Body.String())
	}
	initialTag := read.Header().Get("ETag")
	if rec := do(http.MethodPut, grants, "HTTP_ADMISSION_NIGHT", initialTag, "X-Test-Step-Up", "false"); rec.Code != 403 {
		t.Fatalf("step-up: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, grants, "UNKNOWN_ADMISSION", initialTag); rec.Code != 422 {
		t.Fatalf("unknown service: %d %s", rec.Code, rec.Body.String())
	}
	updated := do(http.MethodPut, grants, "HTTP_ADMISSION_NIGHT", initialTag)
	if updated.Code != 200 || updated.Header().Get("ETag") == initialTag {
		t.Fatalf("update: %d %s", updated.Code, updated.Body.String())
	}
	if rec := do(http.MethodPut, grants, "HTTP_ADMISSION_NIGHT", initialTag); rec.Code != 412 {
		t.Fatalf("stale: %d %s", rec.Code, rec.Body.String())
	}
	var view map[string]any
	if err := json.Unmarshal(updated.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view["serviceCode"] != "HTTP_ADMISSION_NIGHT" || view["requireReportAdmissionDate"] != true {
		t.Fatalf("updated body: %v", view)
	}
	for _, tc := range []struct {
		grants  string
		headers []string
	}{
		{"program.manage", nil},
		{grants, []string{"X-Test-Step-Up", "false"}},
		{grants, []string{"X-Test-App", "provider"}},
	} {
		req := httptest.NewRequest(http.MethodPut, path, nil)
		req.Header.Set(permsHeader, tc.grants)
		for i := 0; i+1 < len(tc.headers); i += 2 {
			req.Header.Set(tc.headers[i], tc.headers[i+1])
		}
		rec := httptest.NewRecorder()
		// The stored-result hook must reject a replay before middleware sends its cached success.
		gate := chi.NewRouter()
		gate.Use(routerContextForAdmission(s, tc.grants, tc.headers))
		gate.Put("/api/v1/admin/programs/{programId}/admission-service", func(w http.ResponseWriter, r *http.Request) {
			if !h.AdmissionConfigStoredResultGate(w, r) {
				w.WriteHeader(200)
			}
		})
		gate.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Fatalf("stored replay gate: %d %s", rec.Code, rec.Body.String())
		}
	}
}

func routerContextForAdmission(s *server, permissions string, headers []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rc := identity.RequestContext{
				TenantID: s.tenant, MembershipID: s.membership, App: identity.AppBackoffice,
				Principal: identity.Principal{ActorID: s.actor}, StepUpValid: true,
				Permissions: map[string]struct{}{}, PermissionScopes: map[string][]identity.Scope{},
			}
			for _, p := range strings.Split(permissions, ",") {
				if p == "" {
					continue
				}
				rc.Permissions[p] = struct{}{}
				rc.PermissionScopes[p] = []identity.Scope{{Type: "TENANT"}}
			}
			for i := 0; i+1 < len(headers); i += 2 {
				if headers[i] == "X-Test-App" && headers[i+1] == "provider" {
					rc.App = identity.AppProvider
				}
				if headers[i] == "X-Test-Step-Up" && headers[i+1] == "false" {
					rc.StepUpValid = false
				}
			}
			next.ServeHTTP(w, r.WithContext(identity.WithRequestContext(r.Context(), rc)))
		})
	}
}
