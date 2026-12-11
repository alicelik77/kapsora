package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitPending(t *testing.T, g *admissionGate, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(g.pending) == want {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("pending=%d, want %d", len(g.pending), want)
}

func receiveStatus(t *testing.T, done <-chan int) int {
	t.Helper()
	select {
	case status := <-done:
		return status
	case <-time.After(3 * time.Second):
		t.Fatal("request did not finish")
		return 0
	}
}

func assertAdmissionProblem(t *testing.T, rec *httptest.ResponseRecorder, path string) {
	t.Helper()
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Content-Type") != "application/problem+json" ||
		rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Retry-After") != "1" {
		t.Fatalf("admission response: status=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	var body struct {
		Type, Title, Code, Instance string
		Status                      int
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Type != "https://errors.kapsora.example/generic/service-unavailable" || body.Title == "" ||
		body.Code != "SERVICE_NOT_READY" || body.Status != 503 || body.Instance != path {
		t.Fatalf("admission problem: %+v", body)
	}
}

func TestAdmissionFourActiveAndOrdinaryBurst(t *testing.T) {
	g := newAdmissionGate(4, 16, 2*time.Second)
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	entered := make(chan struct{}, 12)
	var active, peak atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := active.Add(1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		entered <- struct{}{}
		<-release
		active.Add(-1)
		w.WriteHeader(http.StatusNoContent)
	})
	var wg sync.WaitGroup
	statuses := make(chan int, 12)
	launch := func() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			g.serve(rec, httptest.NewRequest(http.MethodGet, "/api/v1/claims", nil), handler)
			statuses <- rec.Code
		}()
	}
	for range 4 {
		launch()
	}
	for range 4 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("initial handler did not enter")
		}
	}
	for range 8 {
		launch()
	}
	waitPending(t, g, 8)
	releaseOnce.Do(func() { close(release) })
	for range 12 {
		if status := receiveStatus(t, statuses); status != http.StatusNoContent {
			t.Fatalf("burst status=%d", status)
		}
	}
	wg.Wait()
	if peak.Load() != 4 || active.Load() != 0 || len(g.active) != 0 || len(g.pending) != 0 {
		t.Fatalf("peak=%d active=%d slots=%d pending=%d", peak.Load(), active.Load(), len(g.active), len(g.pending))
	}
}

func TestAdmissionPendingBoundAndProblemContract(t *testing.T) {
	g := newAdmissionGate(1, 2, time.Second)
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	entered := make(chan struct{}, 3)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusNoContent)
	})
	done := make(chan int, 3)
	request := func() {
		go func() {
			rec := httptest.NewRecorder()
			g.serve(rec, httptest.NewRequest(http.MethodGet, "/api/v1/slow", nil), handler)
			done <- rec.Code
		}()
	}
	request()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("active handler did not enter")
	}
	request()
	request()
	waitPending(t, g, 2)
	rec := httptest.NewRecorder()
	g.serve(rec, httptest.NewRequest(http.MethodGet, "/api/v1/slow?private=ignored", nil), handler)
	assertAdmissionProblem(t, rec, "/api/v1/slow")
	select {
	case <-entered:
		t.Fatal("overflow entered handler")
	default:
	}
	releaseOnce.Do(func() { close(release) })
	for range 3 {
		if status := receiveStatus(t, done); status != http.StatusNoContent {
			t.Fatalf("admitted status=%d", status)
		}
	}
	if len(g.active) != 0 || len(g.pending) != 0 {
		t.Fatal("capacity leaked")
	}
}

func TestAdmissionTimeoutReleasesPendingCapacity(t *testing.T) {
	g := newAdmissionGate(1, 1, 40*time.Millisecond)
	g.active <- struct{}{}
	defer func() { <-g.active }()
	var entries atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { entries.Add(1); w.WriteHeader(204) })
	for range 2 {
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			rec := httptest.NewRecorder()
			g.serve(rec, httptest.NewRequest(http.MethodGet, "/api", nil), handler)
			done <- rec
		}()
		waitPending(t, g, 1)
		select {
		case rec := <-done:
			assertAdmissionProblem(t, rec, "/api")
		case <-time.After(time.Second):
			t.Fatal("queued request did not time out")
		}
		waitPending(t, g, 0)
	}
	if entries.Load() != 0 {
		t.Fatal("timed out request entered handler")
	}
}

func TestAdmissionQueuedCancellationAndDeadline(t *testing.T) {
	g := newAdmissionGate(1, 1, time.Second)
	g.active <- struct{}{}
	var entries atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { entries.Add(1); w.WriteHeader(204) })
	for _, makeContext := range []func() (context.Context, context.CancelFunc){
		func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
		func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 60*time.Millisecond)
		},
	} {
		ctx, cancel := makeContext()
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			rec := httptest.NewRecorder()
			g.serve(rec, httptest.NewRequest(http.MethodGet, "/api/v1/queued", nil).WithContext(ctx), handler)
			done <- rec
		}()
		waitPending(t, g, 1)
		if _, ok := ctx.Deadline(); !ok {
			cancel()
		}
		select {
		case rec := <-done:
			if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
				t.Fatal("canceled caller received a response")
			}
		case <-time.After(time.Second):
			t.Fatal("canceled request did not exit")
		}
		cancel()
		waitPending(t, g, 0)
	}
	if entries.Load() != 0 {
		t.Fatal("canceled request entered handler")
	}
	<-g.active
	rec := httptest.NewRecorder()
	g.serve(rec, httptest.NewRequest(http.MethodGet, "/api", nil), handler)
	if rec.Code != 204 || entries.Load() != 1 || len(g.active) != 0 {
		t.Fatal("active capacity not reusable after cancellation")
	}
}

func TestAdmissionCanceledBeforeFreeSlotNeverEnters(t *testing.T) {
	g := newAdmissionGate(1, 1, time.Second)
	var entries atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { entries.Add(1) })
	for range 25 {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rec := httptest.NewRecorder()
		g.serve(rec, httptest.NewRequest(http.MethodGet, "/api", nil).WithContext(ctx), handler)
		if rec.Body.Len() != 0 || len(rec.Header()) != 0 || len(g.active) != 0 {
			t.Fatal("already-canceled caller took capacity or received a response")
		}
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	g.serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api", nil).WithContext(ctx), handler)
	if entries.Load() != 0 || len(g.active) != 0 {
		t.Fatal("expired caller entered handler")
	}
}

func TestAdmissionReleaseAndCancellationBoundary(t *testing.T) {
	g := newAdmissionGate(1, 1, time.Second)
	var entries atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { entries.Add(1); w.WriteHeader(204) })
	for range 50 {
		g.active <- struct{}{}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			g.serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api", nil).WithContext(ctx), handler)
			close(done)
		}()
		waitPending(t, g, 1)
		cancel()
		<-g.active
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("boundary request did not finish")
		}
		if len(g.active) != 0 || len(g.pending) != 0 {
			t.Fatal("boundary leaked admission capacity")
		}
	}
	if entries.Load() != 0 {
		t.Fatal("canceled boundary request entered handler")
	}
}

func TestAdmissionHandlerCompletionAndPanicRelease(t *testing.T) {
	g := newAdmissionGate(1, 1, time.Second)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("handler did not panic")
			}
		}()
		g.serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api", nil), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("synthetic test panic")
		}))
	}()
	if len(g.active) != 0 {
		t.Fatal("panic leaked active slot")
	}
	rec := httptest.NewRecorder()
	g.serve(rec, httptest.NewRequest(http.MethodGet, "/api", nil), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	if rec.Code != 204 || len(g.active) != 0 {
		t.Fatal("completed handler did not release slot")
	}
}

func TestAdmissionHealthAndStaticBypass(t *testing.T) {
	g := newAdmissionGate(1, 1, time.Second)
	g.active <- struct{}{}
	s := &state{admission: g, api: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }),
		ready: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }), initialized: true}
	queued := make(chan struct{})
	go func() {
		s.serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/slow", nil))
		close(queued)
	}()
	waitPending(t, g, 1)
	// The web applications are built into assets/ by the release build and are
	// not in the repository, so what "/" answers depends on whether they were
	// built. The gate must not change that answer either way.
	ungated := httptest.NewRecorder()
	staticHandler().ServeHTTP(ungated, httptest.NewRequest(http.MethodGet, "/", nil))
	for _, tc := range []struct {
		path string
		want int
	}{{"/health", 200}, {"/health/live", 200}, {"/health/ready", 200}, {"/health/unknown", 404}, {"/", ungated.Code}} {
		rec := httptest.NewRecorder()
		s.serve(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("%s: got %d want %d", tc.path, rec.Code, tc.want)
		}
	}
	<-g.active
	select {
	case <-queued:
	case <-time.After(time.Second):
		t.Fatal("queued API did not finish")
	}
}

func TestAdmissionAPIInitializationProblem(t *testing.T) {
	s := &state{admission: newAdmissionGate(1, 1, time.Second)}
	for _, path := range []string{"/api", "/api/v1/session?private=ignored"} {
		rec := httptest.NewRecorder()
		s.serve(rec, httptest.NewRequest(http.MethodGet, path, nil))
		want := path
		if path != "/api" {
			want = "/api/v1/session"
		}
		assertAdmissionProblem(t, rec, want)
	}
	rec := httptest.NewRecorder()
	s.serve(rec, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if rec.Code != 503 || rec.Header().Get("Content-Type") == "application/problem+json" {
		t.Fatalf("preinitialization readiness changed: %d %v", rec.Code, rec.Header())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec = httptest.NewRecorder()
	s.serve(rec, httptest.NewRequest(http.MethodGet, "/api", nil).WithContext(ctx))
	if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
		t.Fatal("preinitialization cancellation wrote to abandoned caller")
	}
}
