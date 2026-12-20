package checker

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/takuya-q/pulsewatch/internal/domain"
	"github.com/takuya-q/pulsewatch/internal/netguard"
)

const (
	maxBodyReadBytes    int64 = 64 * 1024
	maxRedirects              = 5
	defaultDialTimeout        = 5 * time.Second
	defaultProbeTimeout       = 5 * time.Second
	maxErrorMsgLen            = 256
	userAgent                 = "PulseWatch/1.0"
)

type Prober interface {
	Probe(ctx context.Context, m domain.Monitor) domain.CheckResult
}

type HTTPChecker struct {
	client          *http.Client
	allowPrivateIPs bool
}

func NewHTTPChecker(allowPrivateIPs bool) *HTTPChecker {
	return &HTTPChecker{
		client: &http.Client{
			Transport:     netguard.NewSafeTransport(allowPrivateIPs, defaultDialTimeout),
			CheckRedirect: netguard.NewRedirectPolicy(maxRedirects, allowPrivateIPs),
		},
		allowPrivateIPs: allowPrivateIPs,
	}
}

func (c *HTTPChecker) CloseIdleConnections() {
	c.client.CloseIdleConnections()
}

func (c *HTTPChecker) Probe(ctx context.Context, m domain.Monitor) domain.CheckResult {
	start := time.Now()

	if _, err := netguard.ValidateURL(m.URL, c.allowPrivateIPs); err != nil {
		msg := truncateError(err.Error())
		return domain.CheckResult{
			MonitorID:    m.ID,
			OK:           false,
			LatencyMS:    elapsedMS(start),
			ErrorMessage: &msg,
			CheckedAt:    time.Now().UTC(),
		}
	}

	timeout := time.Duration(m.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, m.URL, nil)
	if err != nil {
		msg := truncateError(err.Error())
		return domain.CheckResult{
			MonitorID:    m.ID,
			OK:           false,
			LatencyMS:    elapsedMS(start),
			ErrorMessage: &msg,
			CheckedAt:    time.Now().UTC(),
		}
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.client.Do(req)
	if err != nil {
		msg := truncateError(err.Error())
		return domain.CheckResult{
			MonitorID:    m.ID,
			OK:           false,
			LatencyMS:    elapsedMS(start),
			ErrorMessage: &msg,
			CheckedAt:    time.Now().UTC(),
		}
	}

	_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyReadBytes))
	_ = resp.Body.Close()

	statusCode := resp.StatusCode
	latencyMS := elapsedMS(start)
	checkedAt := time.Now().UTC()

	if readErr != nil {
		msg := truncateError(readErr.Error())
		return domain.CheckResult{
			MonitorID:    m.ID,
			OK:           false,
			StatusCode:   &statusCode,
			LatencyMS:    latencyMS,
			ErrorMessage: &msg,
			CheckedAt:    checkedAt,
		}
	}

	expected := m.ExpectedStatus
	if expected <= 0 {
		expected = http.StatusOK
	}
	if statusCode != expected {
		msg := truncateError(fmt.Sprintf("unexpected status code %d (expected %d)", statusCode, expected))
		return domain.CheckResult{
			MonitorID:    m.ID,
			OK:           false,
			StatusCode:   &statusCode,
			LatencyMS:    latencyMS,
			ErrorMessage: &msg,
			CheckedAt:    checkedAt,
		}
	}

	return domain.CheckResult{
		MonitorID:  m.ID,
		OK:         true,
		StatusCode: &statusCode,
		LatencyMS:  latencyMS,
		CheckedAt:  checkedAt,
	}
}

func elapsedMS(start time.Time) int {
	ms := int(time.Since(start).Milliseconds())
	if ms < 0 {
		return 0
	}
	return ms
}

func truncateError(msg string) string {
	if len(msg) <= maxErrorMsgLen {
		return msg
	}
	return msg[:maxErrorMsgLen]
}
