package ratelimit

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type failingLimiter struct {
	err error
}

func (l failingLimiter) Allow(context.Context, string, Policy) (Decision, error) {
	return Decision{}, l.err
}

func TestMiddlewareFailsOpenAndLogsWhenLimiterErrors(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	limiterErr := errors.New("synthetic limiter failure")
	calls := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("X-Handler", "reached")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "handler response")
	})
	key := func(*http.Request) (string, bool) { return "test-key", true }
	handler := Middleware(failingLimiter{err: limiterErr}, key, Policy{PerMinute: 10, Burst: 2}, logger)(next)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/test", nil))

	if calls != 1 {
		t.Fatalf("next handler called %d times, want 1", calls)
	}
	if rec.Code != http.StatusAccepted || rec.Body.String() != "handler response" || rec.Header().Get("X-Handler") != "reached" {
		t.Fatalf("handler response changed: status=%d body=%q headers=%v", rec.Code, rec.Body.String(), rec.Header())
	}
	for _, name := range []string{"X-RateLimit-Limit", "X-RateLimit-Remaining", "Retry-After"} {
		if got := rec.Header().Get(name); got != "" {
			t.Errorf("unexpected rate-limit header %s=%q", name, got)
		}
	}
	if strings.Contains(rec.Body.String(), "RATE_LIMITED") || rec.Code == http.StatusTooManyRequests {
		t.Fatalf("limiter failure was reported as a rate limit: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if got := logs.String(); !strings.Contains(got, "WARN") || !strings.Contains(got, "rate limiter unavailable; allowing request") || !strings.Contains(got, limiterErr.Error()) {
		t.Fatalf("limiter failure warning missing from log: %q", got)
	}
}
