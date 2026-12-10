// Package telemetry emits bounded, secret-free aggregate measurements through the
// process logger. A private JSONL sink is available for local tests. It is opt-in
// and deliberately has no HTTP endpoint or network listener.
package telemetry

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

var durationBoundsMS = [...]int64{5, 10, 25, 50, 100, 250, 500, 1000, 1500, 3000, 5000, 10000}

// Observer receives only fixed operation and status classes, never paths or parameters.
type Observer interface {
	ObserveHTTP(operation, status string, elapsed time.Duration)
}

type httpCount struct {
	Count    uint64     `json:"count"`
	Duration [13]uint64 `json:"durationBucketsMS"`
}

// Collector serializes a bounded set of counters and samples. The caller closes it.
type Collector struct {
	mu           sync.Mutex
	file         *os.File
	logger       *slog.Logger
	http         map[string]*httpCount
	notification map[string]*httpCount
	closed       bool
}

// NewLog emits aggregates through the process's existing structured logger.
func NewLog(logger *slog.Logger) *Collector {
	return &Collector{logger: logger, http: make(map[string]*httpCount), notification: make(map[string]*httpCount)}
}

// Open creates a private local JSONL output. The operator supplies the path explicitly.
func Open(path string) (*Collector, error) {
	if path == "" {
		return nil, errors.New("telemetry output path is required")
	}
	// The explicit operator/test path is never taken from a request or runtime
	// configuration; production uses NewLog and does not open telemetry files.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600) // #nosec G304 -- trusted explicit local output path.
	if err != nil {
		return nil, err
	}
	return &Collector{file: f, http: make(map[string]*httpCount), notification: make(map[string]*httpCount)}, nil
}

// ObserveNotificationMaterialized measures the committed outbox event time to
// message-row creation. Retries can observe the same row again; this is an
// attempt observation, not a distinct-message count or a critical-only SLO.
func (c *Collector) ObserveNotificationMaterialized(status string, lag time.Duration) {
	if status != "QUEUED" && status != "SUPPRESSED" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	v := c.notification[status]
	if v == nil {
		v = &httpCount{}
		c.notification[status] = v
	}
	v.Count++
	ms := lag.Milliseconds()
	i := 0
	for i < len(durationBoundsMS) && ms > durationBoundsMS[i] {
		i++
	}
	v.Duration[i]++
}

// Operation is a closed, fixed classification. Dynamic URL segments are never retained.
func Operation(r *http.Request) string {
	p := r.URL.Path
	switch {
	case p == "/health" || p == "/health/live" || p == "/health/ready":
		return "health"
	case r.Method == http.MethodGet && p == "/api/v1/organizations":
		return "read.organizations"
	case r.Method == http.MethodPost && p == "/api/v1/eligibility/checks":
		return "write.eligibility"
	case r.Method == http.MethodPost && p == "/api/v1/service-requests":
		return "write.service_request"
	case r.Method == http.MethodPost && p == "/api/v1/accommodation/holds":
		return "write.hold"
	case r.Method == http.MethodPost && p == "/api/v1/imports/members":
		return "write.import_stage"
	case r.Method == http.MethodPost && p == "/api/v1/session/login":
		return "auth.login"
	case len(p) >= 5 && p[:5] == "/api/":
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return "api.read_other"
		}
		return "api.write_other"
	default:
		return "static_or_other"
	}
}

func Status(code int) string {
	switch code / 100 {
	case 2:
		return "2xx"
	case 3:
		return "3xx"
	case 4:
		return "4xx"
	case 5:
		return "5xx"
	default:
		return "other"
	}
}

func (c *Collector) ObserveHTTP(operation, status string, elapsed time.Duration) {
	// The interface is safe against accidentally passing unbounded labels.
	if !validOperation(operation) || !validStatus(status) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	key := operation + "/" + status
	v := c.http[key]
	if v == nil {
		v = &httpCount{}
		c.http[key] = v
	}
	v.Count++
	ms := elapsed.Milliseconds()
	i := 0
	for i < len(durationBoundsMS) && ms > durationBoundsMS[i] {
		i++
	}
	v.Duration[i]++
}

func validOperation(s string) bool {
	switch s {
	case "health", "read.organizations", "write.eligibility", "write.service_request", "write.hold", "write.import_stage", "auth.login", "api.read_other", "api.write_other", "static_or_other":
		return true
	}
	return false
}

func validStatus(s string) bool {
	return s == "2xx" || s == "3xx" || s == "4xx" || s == "5xx" || s == "other" || s == "aborted"
}

// Flush writes a single aggregate interval. A failed write retains counters for retry.
func (c *Collector) Flush(now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("telemetry collector closed")
	}
	record := struct {
		Version                     int                   `json:"version"`
		Kind                        string                `json:"kind"`
		At                          time.Time             `json:"at"`
		Bounds                      [12]int64             `json:"durationBoundsMS"`
		HTTP                        map[string]*httpCount `json:"http"`
		NotificationMaterialization map[string]*httpCount `json:"notificationMaterialization"`
	}{1, "interval", now.UTC(), durationBoundsMS, c.http, c.notification}
	b, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if c.file != nil {
		if _, err = c.file.Write(append(b, '\n')); err != nil {
			return err
		}
	} else if c.logger != nil {
		c.logger.Info("telemetry aggregate", "kind", "interval", "at", now.UTC(), "duration_bounds_ms", durationBoundsMS, "http", c.http, "notification_materialization", c.notification)
	}
	c.http = make(map[string]*httpCount)
	c.notification = make(map[string]*httpCount)
	return nil
}

// WriteDB appends one fixed-schema aggregate snapshot.
func (c *Collector) WriteDB(value DBRecord) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("telemetry collector closed")
	}
	if c.file != nil {
		_, err = c.file.Write(append(b, '\n'))
		return err
	}
	if c.logger != nil {
		c.logger.Info("telemetry aggregate", "record", string(b))
	}
	return nil
}

func (c *Collector) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	if c.file != nil {
		return c.file.Close()
	}
	return nil
}

// Wrap measures the actual server response after admission and routing.
func Wrap(next http.Handler, observer Observer) http.Handler {
	if observer == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			if recovered := recover(); recovered != nil {
				observer.ObserveHTTP(Operation(r), "aborted", time.Since(start))
				panic(recovered)
			}
			code := wrapped.Status()
			if code == 0 {
				code = http.StatusOK
			}
			observer.ObserveHTTP(Operation(r), Status(code), time.Since(start))
		}()
		next.ServeHTTP(wrapped, r)
	})
}
