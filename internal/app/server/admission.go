package server

import (
	"net/http"
	"time"

	"github.com/celikbros/kapsora/internal/platform/httpx"
)

const (
	panelActiveHandlers = 4
	panelPendingAPI     = 16
	panelMaxWait        = 2 * time.Second
)

// admissionGate bounds active API handlers and the requests waiting for a slot. It does
// not read bodies, hold database connections, or change the admitted request context.
type admissionGate struct {
	active  chan struct{}
	pending chan struct{}
	maxWait time.Duration
}

func newAdmissionGate(active, pending int, maxWait time.Duration) *admissionGate {
	return &admissionGate{
		active: make(chan struct{}, active), pending: make(chan struct{}, pending), maxWait: maxWait,
	}
}

func admissionUnavailable(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Retry-After", "1")
	httpx.WriteProblem(w, r, httpx.Problem{
		Type:   httpx.ProblemTypeBase + "generic/service-unavailable",
		Title:  "Hizmet şu anda kullanılamıyor",
		Status: http.StatusServiceUnavailable,
		Code:   "SERVICE_NOT_READY",
	})
}

func (g *admissionGate) serve(w http.ResponseWriter, r *http.Request, handler http.Handler) {
	ctx := r.Context()
	if ctx.Err() != nil {
		return
	}
	select {
	case g.active <- struct{}{}:
		defer func() { <-g.active }()
		if ctx.Err() == nil {
			handler.ServeHTTP(w, r)
		}
		return
	default:
	}

	select {
	case g.pending <- struct{}{}:
	default:
		if ctx.Err() == nil {
			admissionUnavailable(w, r)
		}
		return
	}
	pendingHeld := true
	defer func() {
		if pendingHeld {
			<-g.pending
		}
	}()
	deadline := time.Now().Add(g.maxWait)
	timer := time.NewTimer(g.maxWait)
	defer timer.Stop()
	select {
	case g.active <- struct{}{}:
		<-g.pending
		pendingHeld = false
		defer func() { <-g.active }()
		if ctx.Err() != nil {
			return
		}
		if !time.Now().Before(deadline) {
			admissionUnavailable(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	case <-ctx.Done():
		return
	case <-timer.C:
		if ctx.Err() == nil {
			admissionUnavailable(w, r)
		}
	}
}
