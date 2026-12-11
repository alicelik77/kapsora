package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/app/api"
	schedulerapp "github.com/celikbros/kapsora/internal/app/scheduler"
	"github.com/celikbros/kapsora/internal/app/worker"
	"github.com/celikbros/kapsora/internal/demo"
	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/logging"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/panel"
	"github.com/celikbros/kapsora/internal/platform/telemetry"
)

// RunPanel is the single entry point shared by the repository-root and cmd/server binaries.
func RunPanel() error {
	addr, err := panel.Address()
	if err != nil {
		return err
	}
	cfg, err := config.Load("kapsora-server")
	if err != nil {
		return err
	}
	runtime.GOMAXPROCS(1)
	debug.SetMemoryLimit(384 << 20)
	if cfg.DBMaxConns > 6 {
		cfg.DBMaxConns = 6
	}
	// The panel blocks SMTP. Manual handoff is independent and remains available
	// when explicitly enabled; it never runs an external sender.
	cfg.Invitations.DeliveryEnabled = false
	cfg.TrustedProxyCIDRs = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	logger := logging.New(cfg)
	slog.SetDefault(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return Run(ctx, cfg, addr, logger)
}

type state struct {
	mu          sync.RWMutex
	api         http.Handler
	ready       http.Handler
	initialized bool
	admission   *admissionGate
}

func (s *state) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/health" || r.URL.Path == "/health/live" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
		return
	}
	s.mu.RLock()
	handler, ready, initialized := s.api, s.ready, s.initialized
	s.mu.RUnlock()
	if r.URL.Path == "/health/ready" {
		if !initialized {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		ready.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/health/") {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
		if r.Context().Err() != nil {
			return
		}
		if !initialized {
			admissionUnavailable(w, r)
			return
		}
		s.admission.serve(w, r, handler)
		return
	}
	staticHandler().ServeHTTP(w, r)
}

// Run starts one loopback HTTP listener before attempting dependency initialization.
// It uses one bounded pool for the API, worker, and scheduler.
func Run(ctx context.Context, cfg config.Config, addr string, logger *slog.Logger) error {
	// The scheduler holds a session-level leadership lock while jobs and API requests use the pool.
	if cfg.DBMaxConns == 1 {
		return errors.New("KAPSORA_DB_MAX_CONNS must be at least 2 for the combined server")
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	appCtx, cancelApp := context.WithCancel(context.Background())
	defer cancelApp()
	s := &state{admission: newAdmissionGate(panelActiveHandlers, panelPendingAPI, panelMaxWait)}
	var observer telemetry.Observer
	var collector *telemetry.Collector
	if cfg.TelemetryEnabled {
		collector = telemetry.NewLog(logger)
		observer = collector
	}
	server := &http.Server{Handler: telemetry.Wrap(panel.ProxyHeaders(http.HandlerFunc(s.serve)), observer), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	logger.Info("panel HTTP listening", "addr", listener.Addr().String())
	initErr := make(chan error, 1)
	initDone := make(chan struct{})
	var pool *pgxpool.Pool
	var poolMu sync.Mutex
	var telemetryDone chan struct{}
	if collector != nil {
		telemetryDone = make(chan struct{})
		go func() {
			defer close(telemetryDone)
			ticker := time.NewTicker(10 * time.Second)
			defer ticker.Stop()
			intervals := 0
			for {
				select {
				case <-appCtx.Done():
					_ = collector.Flush(time.Now())
					_ = collector.Close()
					return
				case now := <-ticker.C:
					_ = collector.Flush(now)
					intervals++
					if intervals%3 == 0 {
						poolMu.Lock()
						currentPool := pool
						poolMu.Unlock()
						_ = collector.WriteDB(telemetry.SampleDB(appCtx, currentPool))
					}
				}
			}
		}()
	}
	var jobs sync.WaitGroup
	go func() {
		defer close(initDone)
		if cfg.Demo.Enabled && cfg.Documents.Backend != "local" {
			initErr <- errors.New("panel demo requires the configured local document store")
			return
		}
		if cfg.Documents.Backend == "local" {
			store, e := objectstore.NewLocal(objectstore.LocalOptions{Home: cfg.Documents.Home, MaxUploadBytes: cfg.Documents.MaxUploadBytes, BudgetBytes: cfg.Documents.StorageBudgetBytes})
			if e != nil {
				initErr <- fmt.Errorf("initialize local storage: %w", e)
				return
			}
			if e := store.Close(); e != nil {
				initErr <- fmt.Errorf("close local storage initializer: %w", e)
				return
			}
		}
		for appCtx.Err() == nil {
			attemptCtx, cancelAttempt := context.WithTimeout(appCtx, 3*time.Second)
			attempt, e := db.NewPool(attemptCtx, cfg.DatabaseURL, db.PoolOptions{ApplicationName: "kapsora-server", MaxConns: cfg.DBMaxConns})
			cancelAttempt()
			if e != nil {
				logger.Warn("database unavailable", "error", e)
				select {
				case <-appCtx.Done():
					return
				case <-time.After(2 * time.Second):
					continue
				}
			}
			if e = panel.CheckRuntimeRole(appCtx, attempt); e != nil {
				attempt.Close()
				initErr <- e
				return
			}
			if _, e = dbmigrate.Startup(appCtx, attempt); e != nil {
				attempt.Close()
				initErr <- e
				return
			}
			if cfg.Demo.Enabled {
				store, storeErr := objectstore.NewLocal(objectstore.LocalOptions{Home: cfg.Documents.Home, MaxUploadBytes: cfg.Documents.MaxUploadBytes, BudgetBytes: cfg.Documents.StorageBudgetBytes})
				if storeErr != nil {
					attempt.Close()
					initErr <- fmt.Errorf("initialize demo storage: %w", storeErr)
					return
				}
				seedErr := demo.InitializePanelDemo(appCtx, attempt, cfg, logger, store, demo.PanelOptions{
					DirectLogin: cfg.Demo.LoginMode == "direct", InitialPassword: cfg.Demo.InitialPassword,
				})
				closeErr := store.Close()
				if seedErr != nil {
					attempt.Close()
					initErr <- fmt.Errorf("initialize panel demo: %w", seedErr)
					return
				}
				if closeErr != nil {
					attempt.Close()
					initErr <- fmt.Errorf("close demo storage: %w", closeErr)
					return
				}
			}
			checker, e := api.ReadinessChecker(attempt, cfg.Documents)
			if e != nil {
				attempt.Close()
				initErr <- e
				return
			}
			handler, e := api.NewHandler(appCtx, cfg, attempt, logger)
			if e != nil {
				attempt.Close()
				initErr <- e
				return
			}
			poolMu.Lock()
			pool = attempt
			poolMu.Unlock()
			jobErr := make(chan error, 2)
			jobs.Add(2)
			go func() {
				defer jobs.Done()
				e := worker.Run(appCtx, cfg, attempt, logger, worker.Options{DisableSMTP: true, Telemetry: collector})
				if appCtx.Err() == nil {
					if e == nil {
						e = errors.New("worker stopped unexpectedly")
					}
					jobErr <- fmt.Errorf("worker: %w", e)
				}
			}()
			go func() {
				defer jobs.Done()
				e := schedulerapp.Run(appCtx, cfg, attempt, logger)
				if appCtx.Err() == nil {
					if e == nil {
						e = errors.New("scheduler stopped unexpectedly")
					}
					jobErr <- fmt.Errorf("scheduler: %w", e)
				}
			}()
			s.mu.Lock()
			s.api = handler
			s.ready = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if checker.Run(r.Context()).Status != "UP" {
					http.Error(w, "not ready", http.StatusServiceUnavailable)
					return
				}
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				_, _ = w.Write([]byte("ready\n"))
			})
			s.initialized = true
			s.mu.Unlock()
			logger.Info("panel initialized")
			select {
			case e := <-jobErr:
				initErr <- e
			case <-appCtx.Done():
			}
			return
		}
	}()
	var exitErr error
	select {
	case <-ctx.Done():
	case e := <-serveErr:
		if !errors.Is(e, http.ErrServerClosed) {
			exitErr = e
		}
	case e := <-initErr:
		exitErr = e
	}
	// Stop accepting new requests and drain in-flight requests before stopping jobs.
	shutdownCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if e := server.Shutdown(shutdownCtx); e != nil && exitErr == nil {
		exitErr = e
	}
	cancelApp()
	if telemetryDone != nil {
		select {
		case <-telemetryDone:
		case <-shutdownCtx.Done():
			if exitErr == nil {
				exitErr = errors.New("telemetry shutdown timed out")
			}
		}
	}
	select {
	case <-initDone:
	case <-shutdownCtx.Done():
		if exitErr == nil {
			exitErr = errors.New("initialization shutdown timed out")
		}
		return exitErr
	}
	jobsDone := make(chan struct{})
	go func() { jobs.Wait(); close(jobsDone) }()
	select {
	case <-jobsDone:
	case <-shutdownCtx.Done():
		if exitErr == nil {
			exitErr = errors.New("background shutdown timed out")
		}
		return exitErr
	}
	s.mu.RLock()
	apiHandler := s.api
	s.mu.RUnlock()
	if closer, ok := apiHandler.(interface{ Close() error }); ok {
		if e := closer.Close(); e != nil && exitErr == nil {
			exitErr = fmt.Errorf("close API storage: %w", e)
		}
	}
	poolMu.Lock()
	closingPool := pool
	poolMu.Unlock()
	if closingPool != nil {
		closed := make(chan struct{})
		go func() { closingPool.Close(); close(closed) }()
		select {
		case <-closed:
		case <-shutdownCtx.Done():
			if exitErr == nil {
				exitErr = errors.New("database pool shutdown timed out")
			}
		}
	}
	return exitErr
}
