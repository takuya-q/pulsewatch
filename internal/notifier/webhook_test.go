package notifier

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func makeTransition(webhookURL string, event domain.IncidentEventKind) domain.CheckTransition {
	errMsg := "connection reset by peer"
	return domain.CheckTransition{
		Monitor: domain.Monitor{
			ID:         42,
			Name:       "Example API",
			URL:        "https://api.example.com/health",
			Status:     domain.StatusDown,
			WebhookURL: &webhookURL,
		},
		Check: domain.CheckResult{
			ErrorMessage: &errMsg,
			CheckedAt:    time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC),
		},
		EventKind: event,
		Incident:  &domain.Incident{ID: 7},
	}
}

func TestWebhookNotifier_RetrySuccessWithBackoff(t *testing.T) {
	var attempts atomic.Int32
	var gotEventHeader string
	var gotPayload WebhookPayload
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var payload WebhookPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode payload: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		gotEventHeader = r.Header.Get("X-PulseWatch-Event")
		gotPayload = payload
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	n := NewWebhookNotifierWithOptions(true, 4, 3, 15*time.Millisecond, time.Second, testLogger())
	defer n.CloseIdleConnections()

	// Cancel parent context right after calling Notify to confirm delivery uses WithoutCancel.
	ctx, cancel := context.WithCancel(context.Background())
	n.Notify(ctx, makeTransition(srv.URL, domain.EventOpened))
	cancel()

	n.Wait()

	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotEventHeader != string(domain.EventOpened) {
		t.Fatalf("expected X-PulseWatch-Event %q, got %q", domain.EventOpened, gotEventHeader)
	}
	if gotPayload.Event != string(domain.EventOpened) || gotPayload.MonitorID != 42 || gotPayload.MonitorName != "Example API" {
		t.Fatalf("unexpected payload: %+v", gotPayload)
	}
	if gotPayload.IncidentID == nil || *gotPayload.IncidentID != 7 {
		t.Fatalf("expected incident_id 7, got %+v", gotPayload.IncidentID)
	}
	if gotPayload.Error != "connection reset by peer" {
		t.Fatalf("expected error message to be forwarded, got %q", gotPayload.Error)
	}
}

func TestWebhookNotifier_NoRetryOnClientError(t *testing.T) {
	var attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	n := NewWebhookNotifierWithOptions(true, 4, 3, 15*time.Millisecond, time.Second, testLogger())
	defer n.CloseIdleConnections()

	n.Notify(context.Background(), makeTransition(srv.URL, domain.EventOpened))
	n.Wait()

	if got := attempts.Load(); got != 1 {
		t.Fatalf("expected 1 attempt on 400 Bad Request, got %d", got)
	}
}

func TestWebhookNotifier_SSRFBlocked(t *testing.T) {
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	n := NewWebhookNotifierWithOptions(false, 4, 2, 10*time.Millisecond, time.Second, testLogger())
	defer n.CloseIdleConnections()

	n.Notify(context.Background(), makeTransition(srv.URL, domain.EventOpened))
	n.Wait()

	if got := hits.Load(); got != 0 {
		t.Fatalf("expected SSRF guard to block request (0 hits), got %d", got)
	}
}

func TestWebhookNotifier_ConcurrencySemaphore(t *testing.T) {
	var inFlight atomic.Int32
	var maxObserved atomic.Int32
	var completed atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxObserved.Load()
			if cur <= prev || maxObserved.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		inFlight.Add(-1)
		completed.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	n := NewWebhookNotifierWithOptions(true, 2, 1, 10*time.Millisecond, time.Second, testLogger())
	defer n.CloseIdleConnections()

	const total = 8
	for range total {
		n.Notify(context.Background(), makeTransition(srv.URL, domain.EventResolved))
	}
	n.Wait()

	if got := completed.Load(); got != total {
		t.Fatalf("expected %d completed webhooks, got %d", total, got)
	}
	if got := maxObserved.Load(); got > 2 {
		t.Fatalf("expected max concurrency <= 2, observed %d", got)
	}
}
