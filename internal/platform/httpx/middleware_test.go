package httpx

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func TestRequestIDAcceptsUUIDAndReplacesGarbage(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFrom(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))

	valid := uuid.NewString()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(RequestIDHeader, valid)
	h.ServeHTTP(rec, req)
	if seen != valid || rec.Header().Get(RequestIDHeader) != valid {
		t.Fatalf("valid request id not preserved: ctx=%q header=%q", seen, rec.Header().Get(RequestIDHeader))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(RequestIDHeader, "<script>alert(1)</script>")
	h.ServeHTTP(rec, req)
	if _, err := uuid.Parse(seen); err != nil {
		t.Fatalf("garbage request id was not replaced by a UUID: %q", seen)
	}
	if rec.Header().Get(RequestIDHeader) != seen {
		t.Fatalf("response header %q != context id %q", rec.Header().Get(RequestIDHeader), seen)
	}
}

func TestRecovererWritesProblemWithoutLeakingPanic(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := RequestID(Recoverer(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("secret database password leaked?")
	})))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
	body := rec.Body.String()
	if strings.Contains(body, "secret") {
		t.Fatalf("panic value leaked into response: %s", body)
	}
	var p Problem
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("invalid problem json: %v", err)
	}
	if p.Code != "INTERNAL_ERROR" || p.TraceID == "" || p.Instance != "/boom" {
		t.Fatalf("unexpected problem: %+v", p)
	}
}

func TestRequestLoggerCountsStatusAndBytes(t *testing.T) {
	var buf strings.Builder
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	r := chi.NewRouter()
	r.Use(RequestLogger(logger))
	r.Route("/api/v1", func(inner chi.Router) {
		inner.Post("/things/{thingId}", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("hello"))
		})
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/things/private-identifier?query-private-marker=secret", nil))

	line := buf.String()
	for _, want := range []string{`"status":201`, `"bytes":5`, `"route":"/api/v1/things/{thingId}"`} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line missing %s: %s", want, line)
		}
	}
	for _, secret := range []string{"private-identifier", "query-private-marker"} {
		if strings.Contains(line, secret) {
			t.Fatalf("request data %q leaked into log: %s", secret, line)
		}
	}
}

func TestRequestLoggerUsesFixedFallbackForUnmatchedPathAndMethod(t *testing.T) {
	var buf strings.Builder
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	r := chi.NewRouter()
	r.Use(RequestLogger(logger))
	r.Get("/known", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("private-identifier", "/unknown/private-identifier", nil))
	line := buf.String()
	for _, want := range []string{`"route":"<unmatched>"`, `"method":"OTHER"`, `"status":405`} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line missing %s: %s", want, line)
		}
	}
	if strings.Contains(line, "private-identifier") {
		t.Fatalf("unmatched request data leaked into log: %s", line)
	}
}

func TestRecovererOmitsPanicValueAndRequestTarget(t *testing.T) {
	var buf strings.Builder
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	r := chi.NewRouter()
	r.Use(RequestID, Recoverer(logger), RequestLogger(logger))
	r.Get("/imports/{importId}", func(http.ResponseWriter, *http.Request) {
		panic("private-identifier")
	})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/imports/private-identifier?value=private-identifier", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	line := buf.String()
	for _, want := range []string{`"route":"/imports/{importId}"`, `"panic_type":"string"`, `"request_id":`} {
		if !strings.Contains(line, want) {
			t.Fatalf("panic log missing %s: %s", want, line)
		}
	}
	if strings.Contains(line, "private-identifier") {
		t.Fatalf("panic or request data leaked into log: %s", line)
	}
}
