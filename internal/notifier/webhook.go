package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/takuya-q/pulsewatch/internal/domain"
	"github.com/takuya-q/pulsewatch/internal/netguard"
)

const (
	defaultConcurrency    = 10
	defaultDialTimeout    = 5 * time.Second
	defaultRequestTimeout = 5 * time.Second
	defaultMaxRedirects   = 5
	defaultMaxAttempts    = 3
	defaultBaseBackoff    = 1 * time.Second
	maxResponseDrain      = 16 * 1024
	userAgent             = "PulseWatch/1.0"
)

type WebhookPayload struct {
	Event       string    `json:"event"`
	MonitorID   int64     `json:"monitor_id"`
	MonitorName string    `json:"monitor_name"`
	MonitorURL  string    `json:"monitor_url"`
	Status      string    `json:"status"`
	Error       string    `json:"error,omitempty"`
	IncidentID  *int64    `json:"incident_id,omitempty"`
	OccurredAt  time.Time `json:"occurred_at"`
}

type WebhookNotifier struct {
	client          *http.Client
	allowPrivateIPs bool
	sem             chan struct{}
	wg              sync.WaitGroup
	maxAttempts     int
	baseBackoff     time.Duration
	reqTimeout      time.Duration
	logger          *slog.Logger
}

func NewWebhookNotifier(allowPrivateIPs bool, concurrency int, logger *slog.Logger) *WebhookNotifier {
	return NewWebhookNotifierWithOptions(
		allowPrivateIPs,
		concurrency,
		defaultMaxAttempts,
		defaultBaseBackoff,
		defaultRequestTimeout,
		logger,
	)
}

func NewWebhookNotifierWithOptions(
	allowPrivateIPs bool,
	concurrency, maxAttempts int,
	baseBackoff, reqTimeout time.Duration,
	logger *slog.Logger,
) *WebhookNotifier {
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	if baseBackoff <= 0 {
		baseBackoff = defaultBaseBackoff
	}
	if reqTimeout <= 0 {
		reqTimeout = defaultRequestTimeout
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &WebhookNotifier{
		client: &http.Client{
			Transport:     netguard.NewSafeTransport(allowPrivateIPs, defaultDialTimeout),
			CheckRedirect: netguard.NewRedirectPolicy(defaultMaxRedirects, allowPrivateIPs),
		},
		allowPrivateIPs: allowPrivateIPs,
		sem:             make(chan struct{}, concurrency),
		maxAttempts:     maxAttempts,
		baseBackoff:     baseBackoff,
		reqTimeout:      reqTimeout,
		logger:          logger,
	}
}

func (n *WebhookNotifier) Notify(ctx context.Context, transition domain.CheckTransition) {
	if transition.EventKind == domain.EventNone || transition.Monitor.WebhookURL == nil {
		return
	}
	targetURL := strings.TrimSpace(*transition.Monitor.WebhookURL)
	if targetURL == "" {
		return
	}

	if _, err := netguard.ValidateURL(targetURL, n.allowPrivateIPs); err != nil {
		n.logger.Warn("webhook URL rejected", "monitor_id", transition.Monitor.ID, "error", err)
		return
	}

	occurredAt := transition.Check.CheckedAt
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}

	payload := WebhookPayload{
		Event:       string(transition.EventKind),
		MonitorID:   transition.Monitor.ID,
		MonitorName: transition.Monitor.Name,
		MonitorURL:  transition.Monitor.URL,
		Status:      string(transition.Monitor.Status),
		OccurredAt:  occurredAt,
	}
	if transition.Check.ErrorMessage != nil {
		payload.Error = *transition.Check.ErrorMessage
	}
	if transition.Incident != nil {
		id := transition.Incident.ID
		payload.IncidentID = &id
	}

	body, err := json.Marshal(payload)
	if err != nil {
		n.logger.Error("failed to marshal webhook payload", "monitor_id", transition.Monitor.ID, "error", err)
		return
	}

	deliveryBudget := time.Duration(n.maxAttempts)*(n.reqTimeout+n.baseBackoff*4) + 2*time.Second
	baseCtx := context.WithoutCancel(ctx)
	event := string(transition.EventKind)
	monitorID := transition.Monitor.ID

	n.wg.Add(1)
	go func() {
		defer n.wg.Done()

		deliveryCtx, cancel := context.WithTimeout(baseCtx, deliveryBudget)
		defer cancel()

		select {
		case n.sem <- struct{}{}:
			defer func() { <-n.sem }()
		case <-deliveryCtx.Done():
			n.logger.Warn("webhook dropped waiting for concurrency slot", "monitor_id", monitorID, "event", event, "error", deliveryCtx.Err())
			return
		}

		n.deliverWithRetry(deliveryCtx, monitorID, targetURL, event, body)
	}()
}

func (n *WebhookNotifier) Wait() {
	n.wg.Wait()
}

func (n *WebhookNotifier) CloseIdleConnections() {
	n.client.CloseIdleConnections()
}

func (n *WebhookNotifier) deliverWithRetry(ctx context.Context, monitorID int64, targetURL, event string, body []byte) {
	for attempt := 1; attempt <= n.maxAttempts; attempt++ {
		statusCode, retryable, err := n.sendOnce(ctx, targetURL, event, body)
		if err == nil {
			n.logger.Debug("webhook delivered", "monitor_id", monitorID, "event", event, "status_code", statusCode, "attempt", attempt)
			return
		}
		if !retryable {
			n.logger.Warn("webhook delivery failed (non-retryable)", "monitor_id", monitorID, "event", event, "status_code", statusCode, "error", err)
			return
		}
		if attempt == n.maxAttempts {
			n.logger.Warn("webhook delivery exhausted retries", "monitor_id", monitorID, "event", event, "attempts", attempt, "status_code", statusCode, "error", err)
			return
		}

		backoff := n.baseBackoff << (attempt - 1)
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			n.logger.Warn("webhook retry canceled", "monitor_id", monitorID, "event", event, "error", ctx.Err())
			return
		case <-timer.C:
		}
	}
}

func (n *WebhookNotifier) sendOnce(ctx context.Context, targetURL, event string, body []byte) (int, bool, error) {
	reqCtx, cancel := context.WithTimeout(ctx, n.reqTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return 0, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("X-PulseWatch-Event", event)

	resp, err := n.client.Do(req)
	if err != nil {
		if errors.Is(err, netguard.ErrForbiddenHost) || errors.Is(err, netguard.ErrInvalidURL) {
			return 0, false, err
		}
		return 0, true, err
	}

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseDrain))
	_ = resp.Body.Close()

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return resp.StatusCode, false, nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return resp.StatusCode, true, fmt.Errorf("unexpected webhook status %d", resp.StatusCode)
	default:
		return resp.StatusCode, false, fmt.Errorf("non-retryable webhook status %d", resp.StatusCode)
	}
}
