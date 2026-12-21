package checker

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

type fakeStore struct {
	mu           sync.Mutex
	monitors     map[int64]domain.Monitor
	recorded     []domain.CheckResult
	recordCtxErr []error
	recordHook   func(ctx context.Context, res domain.CheckResult)
}

func newFakeStore(monitors ...domain.Monitor) *fakeStore {
	mMap := make(map[int64]domain.Monitor, len(monitors))
	for _, m := range monitors {
		mMap[m.ID] = m
	}
	return &fakeStore{monitors: mMap}
}

func (f *fakeStore) ListDueMonitors(_ context.Context, limit int) ([]domain.Monitor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	res := make([]domain.Monitor, 0, len(f.monitors))
	for _, m := range f.monitors {
		res = append(res, m)
		if limit > 0 && len(res) >= limit {
			break
		}
	}
	return res, nil
}

func (f *fakeStore) RecordCheckResult(ctx context.Context, monitorID int64, res domain.CheckResult) (domain.CheckTransition, error) {
	if f.recordHook != nil {
		f.recordHook(ctx, res)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.recordCtxErr = append(f.recordCtxErr, ctx.Err())
	f.recorded = append(f.recorded, res)

	m := f.monitors[monitorID]
	nextStatus, nextFailures, event := domain.ComputeTransition(
		m.Status, m.ConsecutiveFailures, m.FailureThreshold, res.OK,
	)
	m.Status = nextStatus
	m.ConsecutiveFailures = nextFailures
	f.monitors[monitorID] = m

	var inc *domain.Incident
	if event != domain.EventNone {
		inc = &domain.Incident{MonitorID: monitorID, MonitorName: m.Name}
	}
	return domain.CheckTransition{
		Monitor:   m,
		Check:     res,
		EventKind: event,
		Incident:  inc,
	}, nil
}

type fakeNotifier struct {
	mu     sync.Mutex
	events []domain.IncidentEventKind
}

func (n *fakeNotifier) Notify(_ context.Context, t domain.CheckTransition) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.events = append(n.events, t.EventKind)
}

func (n *fakeNotifier) snapshot() []domain.IncidentEventKind {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]domain.IncidentEventKind, len(n.events))
	copy(out, n.events)
	return out
}

type funcProber func(ctx context.Context, m domain.Monitor) domain.CheckResult

func (f funcProber) Probe(ctx context.Context, m domain.Monitor) domain.CheckResult {
	return f(ctx, m)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestHTTPChecker_SuccessAndUnexpectedStatus(t *testing.T) {
	var code atomic.Int32
	code.Store(http.StatusOK)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(code.Load()))
	}))
	defer srv.Close()

	hc := NewHTTPChecker(true)
	defer hc.CloseIdleConnections()

	m := domain.Monitor{ID: 1, URL: srv.URL, TimeoutMS: 2000, ExpectedStatus: http.StatusOK}
	res := hc.Probe(context.Background(), m)
	if !res.OK {
		t.Fatalf("expected OK=true, got false (err=%v)", res.ErrorMessage)
	}
	if res.StatusCode == nil || *res.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %v", res.StatusCode)
	}

	code.Store(http.StatusServiceUnavailable)
	res = hc.Probe(context.Background(), m)
	if res.OK {
		t.Fatal("expected OK=false on 503")
	}
	if res.StatusCode == nil || *res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %v", res.StatusCode)
	}
	if res.ErrorMessage == nil || !strings.Contains(*res.ErrorMessage, "503") {
		t.Fatalf("expected error message mentioning 503, got %v", res.ErrorMessage)
	}
}

func TestHTTPChecker_Timeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	hc := NewHTTPChecker(true)
	defer hc.CloseIdleConnections()

	m := domain.Monitor{ID: 2, URL: srv.URL, TimeoutMS: 60, ExpectedStatus: http.StatusOK}
	res := hc.Probe(context.Background(), m)
	if res.OK {
		t.Fatal("expected OK=false on timeout")
	}
	if res.ErrorMessage == nil || *res.ErrorMessage == "" {
		t.Fatal("expected non-empty error message on timeout")
	}
}

func TestHTTPChecker_LargeBodyCapped(t *testing.T) {
	payload := bytes.Repeat([]byte("A"), 512*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	hc := NewHTTPChecker(true)
	defer hc.CloseIdleConnections()

	m := domain.Monitor{ID: 3, URL: srv.URL, TimeoutMS: 2000, ExpectedStatus: http.StatusOK}
	res := hc.Probe(context.Background(), m)
	if !res.OK {
		t.Fatalf("expected OK=true for large body capped by LimitReader, got err=%v", res.ErrorMessage)
	}
}

func TestHTTPChecker_RedirectLimitAndSSRF(t *testing.T) {
	// Exceeds maxRedirects (5).
	loopSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/next", http.StatusFound)
	}))
	defer loopSrv.Close()

	hcAllow := NewHTTPChecker(true)
	defer hcAllow.CloseIdleConnections()

	res := hcAllow.Probe(context.Background(), domain.Monitor{ID: 4, URL: loopSrv.URL, TimeoutMS: 2000, ExpectedStatus: http.StatusOK})
	if res.OK {
		t.Fatal("expected redirect loop to fail")
	}
	if res.ErrorMessage == nil || !strings.Contains(*res.ErrorMessage, "too many redirects") {
		t.Fatalf("expected 'too many redirects', got %v", res.ErrorMessage)
	}

	// Blocks loopback URL directly when allowPrivateIPs=false.
	hcStrict := NewHTTPChecker(false)
	defer hcStrict.CloseIdleConnections()

	res = hcStrict.Probe(context.Background(), domain.Monitor{ID: 5, URL: loopSrv.URL, TimeoutMS: 2000, ExpectedStatus: http.StatusOK})
	if res.OK {
		t.Fatal("expected loopback URL to be blocked when allowPrivateIPs=false")
	}
	if res.ErrorMessage == nil || !strings.Contains(*res.ErrorMessage, "forbidden host") {
		t.Fatalf("expected 'forbidden host', got %v", res.ErrorMessage)
	}
}

func TestScheduler_DeduplicatesInFlightAndHandlesBusyPool(t *testing.T) {
	t.Run("deduplicates in-flight monitor", func(t *testing.T) {
		store := newFakeStore(domain.Monitor{ID: 1, Name: "slow", Status: domain.StatusUp, FailureThreshold: 2})
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		var probeCalls atomic.Int32

		prober := funcProber(func(_ context.Context, m domain.Monitor) domain.CheckResult {
			probeCalls.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			<-release
			return domain.CheckResult{MonitorID: m.ID, OK: true, CheckedAt: time.Now().UTC()}
		})

		pool := NewPool(prober, store, nil, 2, discardLogger())
		sched := NewScheduler(store, pool, 15*time.Millisecond, discardLogger())

		ctx, cancel := context.WithCancel(context.Background())
		pool.Start(ctx)
		schedDone := make(chan struct{})
		go func() {
			defer close(schedDone)
			sched.Run(ctx)
		}()

		<-started
		// Allow several scheduler ticks while monitor 1 is still running.
		time.Sleep(80 * time.Millisecond)

		if got := probeCalls.Load(); got != 1 {
			t.Errorf("expected exactly 1 in-flight probe, got %d", got)
		}
		if got := sched.InFlightCount(); got != 1 {
			t.Errorf("expected InFlightCount=1, got %d", got)
		}

		close(release)
		cancel()
		<-schedDone
		pool.Wait()

		if got := sched.InFlightCount(); got != 0 {
			t.Fatalf("expected InFlightCount=0 after completion, got %d", got)
		}
	})

	t.Run("saturated pool releases deferred IDs without blocking", func(t *testing.T) {
		store := newFakeStore(
			domain.Monitor{ID: 1, Name: "m1", Status: domain.StatusUp, FailureThreshold: 2},
			domain.Monitor{ID: 2, Name: "m2", Status: domain.StatusUp, FailureThreshold: 2},
			domain.Monitor{ID: 3, Name: "m3", Status: domain.StatusUp, FailureThreshold: 2},
		)
		release := make(chan struct{})
		firstStarted := make(chan struct{}, 1)

		prober := funcProber(func(_ context.Context, m domain.Monitor) domain.CheckResult {
			select {
			case firstStarted <- struct{}{}:
			default:
			}
			<-release
			return domain.CheckResult{MonitorID: m.ID, OK: true, CheckedAt: time.Now().UTC()}
		})

		pool := NewPoolWithQueueSize(prober, store, nil, 1, 1, discardLogger())
		sched := NewScheduler(store, pool, time.Hour, discardLogger())

		ctx, cancel := context.WithCancel(context.Background())
		pool.Start(ctx)

		// First dispatch occupies 1 worker (if picked up) + 1 queue slot; remaining IDs must be released cleanly.
		sched.dispatchOnce(ctx)
		<-firstStarted
		// Second dispatch hits full queue on any ID not already inFlight.
		sched.dispatchOnce(ctx)

		if got := sched.InFlightCount(); got > 2 {
			t.Fatalf("expected at most 2 in-flight monitors with 1 worker and queue size 1, got %d", got)
		}

		close(release)
		cancel()
		pool.Close()
		pool.Wait()

		if got := sched.InFlightCount(); got != 0 {
			t.Fatalf("expected InFlightCount=0 after drain, got %d", got)
		}
	})
}

func TestPool_StateTransitionsAndNotifications(t *testing.T) {
	store := newFakeStore(domain.Monitor{
		ID:               10,
		Name:             "api",
		Status:           domain.StatusUp,
		FailureThreshold: 2,
	})
	notifier := &fakeNotifier{}

	outcomes := []bool{false, false, false, true}
	var idx atomic.Int32
	prober := funcProber(func(_ context.Context, m domain.Monitor) domain.CheckResult {
		i := int(idx.Add(1) - 1)
		return domain.CheckResult{MonitorID: m.ID, OK: outcomes[i], CheckedAt: time.Now().UTC()}
	})

	pool := NewPool(prober, store, notifier, 1, discardLogger())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.Start(ctx)

	for range outcomes {
		done := make(chan struct{})
		if !pool.TryEnqueue(store.monitors[10], func() { close(done) }) {
			t.Fatal("failed to enqueue test job")
		}
		<-done
	}

	pool.Close()
	pool.Wait()

	events := notifier.snapshot()
	if len(events) != 2 {
		t.Fatalf("expected 2 incident events (opened, resolved), got %v", events)
	}
	if events[0] != domain.EventOpened || events[1] != domain.EventResolved {
		t.Fatalf("expected [incident.opened incident.resolved], got %v", events)
	}
}

func TestPool_GracefulShutdownPersistsCompletedCheck(t *testing.T) {
	store := newFakeStore(domain.Monitor{
		ID:               42,
		Name:             "payments",
		Status:           domain.StatusUnknown,
		FailureThreshold: 2,
	})

	ctx, cancel := context.WithCancel(context.Background())
	prober := funcProber(func(_ context.Context, m domain.Monitor) domain.CheckResult {
		// Simulate root context cancellation right as the probe finishes.
		cancel()
		return domain.CheckResult{MonitorID: m.ID, OK: true, LatencyMS: 12, CheckedAt: time.Now().UTC()}
	})

	pool := NewPool(prober, store, nil, 1, discardLogger())
	pool.Start(ctx)

	if !pool.TryEnqueue(store.monitors[42], nil) {
		t.Fatal("failed to enqueue job")
	}
	pool.Close()
	pool.Wait()

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.recorded) != 1 {
		t.Fatalf("expected completed check to be persisted during shutdown, got %d records", len(store.recorded))
	}
	if store.recordCtxErr[0] != nil {
		t.Fatalf("expected non-canceled context for RecordCheckResult, got %v", store.recordCtxErr[0])
	}
}
