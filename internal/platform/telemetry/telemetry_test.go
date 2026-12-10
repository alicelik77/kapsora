package telemetry

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type captureObserver struct {
	operation, status string
	calls             int
}

func (o *captureObserver) ObserveHTTP(operation, status string, _ time.Duration) {
	o.operation, o.status, o.calls = operation, status, o.calls+1
}

func TestWrapperPreservesFlushAndFinalStatusAfterEarlyHints(t *testing.T) {
	observer := &captureObserver{}
	h := Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			t.Fatal("response lost Flusher")
		}
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("stream"))
		w.(http.Flusher).Flush()
	}), observer)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/organizations", nil))
	// ResponseRecorder retains the first 103 unlike a network server; the
	// observer must use the final status tracked by chi's writer.
	if observer.calls != 1 || observer.status != "4xx" || !w.Flushed {
		t.Fatalf("incorrect wrapped response: observer=%+v code=%d flushed=%v", observer, w.Code, w.Flushed)
	}
}

func TestWrapperCountsAbortedHandlerAndRethrows(t *testing.T) {
	observer := &captureObserver{}
	h := Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }), observer)
	func() {
		defer func() {
			recovered := recover()
			if err, ok := recovered.(error); !ok || !errors.Is(err, http.ErrAbortHandler) {
				t.Fatalf("panic was swallowed: %v", recovered)
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/organizations", nil))
	}()
	if observer.calls != 1 || observer.status != "aborted" {
		t.Fatalf("abort was counted as normal: %+v", observer)
	}
}

func TestOperationHasBoundedLabels(t *testing.T) {
	for _, path := range []string{
		"/api/v1/people/84d119d0-689b-4a86-a9d8-98ef55eb31ad?secret=1",
		"/api/v1/service-requests/84d119d0-689b-4a86-a9d8-98ef55eb31ad/cancel",
	} {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		got := Operation(r)
		if got != "api.write_other" || strings.Contains(got, "84d") || strings.Contains(got, "secret") {
			t.Fatalf("unbounded operation label: %q", got)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/accommodation/holds", nil)
	if got := Operation(r); got != "write.hold" {
		t.Fatalf("hold operation = %q", got)
	}
}

func TestUnavailableDBSampleIsNotAZeroMeasurement(t *testing.T) {
	r := SampleDB(context.Background(), nil)
	if r.Outbox.Available || r.Scan.Available || r.Outbox.ErrorClass != "no_pool" || r.Scan.ErrorClass != "no_pool" {
		t.Fatalf("missing pool reported as measured queue: %+v", r)
	}
}

func TestWrapperAndLocalAggregateContainNoRequestData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aggregate.jsonl")
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h := Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "private response", http.StatusConflict)
	}), c)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/people/private-person?token=private-token", strings.NewReader("private-body"))
	h.ServeHTTP(httptest.NewRecorder(), r)
	c.ObserveHTTP("private-person", "2xx", time.Second) // invalid labels are refused.
	c.ObserveNotificationMaterialized("QUEUED", 4*time.Second)
	c.ObserveNotificationMaterialized("private-status", time.Second)
	if err := c.Flush(time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-person", "private-token", "private-body", "private response"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("aggregate leaked %q", secret)
		}
	}
	var record struct {
		HTTP map[string]struct {
			Count   int   `json:"count"`
			Buckets []int `json:"durationBucketsMS"`
		} `json:"http"`
		Notification map[string]struct {
			Count int `json:"count"`
		} `json:"notificationMaterialization"`
	}
	if err := json.Unmarshal(b, &record); err != nil {
		t.Fatal(err)
	}
	if record.HTTP["api.write_other/4xx"].Count != 1 {
		t.Fatalf("wrong aggregate: %s", b)
	}
	if record.Notification["QUEUED"].Count != 1 || len(record.Notification) != 1 {
		t.Fatalf("wrong notification aggregate: %s", b)
	}
	if _, err := bufio.NewReader(strings.NewReader(string(b))).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
}
