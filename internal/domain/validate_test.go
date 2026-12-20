package domain

import (
	"errors"
	"testing"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func TestValidateEmailAndSlug(t *testing.T) {
	if err := ValidateEmail("  User@Example.COM "); err != nil {
		t.Fatalf("expected valid email, got %v", err)
	}
	if err := ValidateEmail("not-an-email"); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for bad email, got %v", err)
	}

	if err := ValidateSlug("my-status-1"); err != nil {
		t.Fatalf("expected valid slug, got %v", err)
	}
	for _, bad := range []string{"ab", "UPPER", "has_underscore", "-lead", "trail-"} {
		if err := ValidateSlug(bad); !errors.Is(err, ErrValidation) {
			t.Errorf("expected ErrValidation for slug %q, got %v", bad, err)
		}
	}
}

func TestValidateCreateMonitor(t *testing.T) {
	in := CreateMonitorInput{
		Name:       "Example API",
		URL:        "https://example.com/health",
		WebhookURL: strPtr("https://hooks.example.com/alert"),
	}
	ApplyCreateDefaults(&in)

	if err := ValidateCreateMonitor(in, false); err != nil {
		t.Fatalf("expected valid monitor input, got %v", err)
	}

	badWebhook := in
	badWebhook.WebhookURL = strPtr("http://127.0.0.1:9000/hook")
	if err := ValidateCreateMonitor(badWebhook, false); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for loopback webhook_url, got %v", err)
	}

	badURL := in
	badURL.URL = "http://192.168.1.10/status"
	if err := ValidateCreateMonitor(badURL, false); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for private monitor url, got %v", err)
	}
	if err := ValidateCreateMonitor(badURL, true); err != nil {
		t.Fatalf("expected private url to pass when allowPrivateIPs=true, got %v", err)
	}

	badInterval := in
	badInterval.IntervalSec = 5
	if err := ValidateCreateMonitor(badInterval, false); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for low interval, got %v", err)
	}
}

func TestValidateUpdateMonitor(t *testing.T) {
	// Empty webhook string is allowed to clear webhook_url.
	clearHook := UpdateMonitorInput{WebhookURL: strPtr("")}
	if err := ValidateUpdateMonitor(clearHook, false); err != nil {
		t.Fatalf("expected empty webhook_url to be allowed for clearing, got %v", err)
	}

	// SSRF webhook must be rejected on PATCH as well.
	ssrfHook := UpdateMonitorInput{WebhookURL: strPtr("http://169.254.169.254/latest")}
	if err := ValidateUpdateMonitor(ssrfHook, false); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for SSRF webhook on update, got %v", err)
	}

	// Bad threshold must be rejected.
	badThreshold := UpdateMonitorInput{FailureThreshold: intPtr(25)}
	if err := ValidateUpdateMonitor(badThreshold, false); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for threshold > 10, got %v", err)
	}
}

func TestComputeTransition(t *testing.T) {
	cases := []struct {
		name         string
		status       MonitorStatus
		failures     int
		threshold    int
		checkOK      bool
		wantStatus   MonitorStatus
		wantFailures int
		wantEvent    IncidentEventKind
	}{
		{"unknown -> up on success", StatusUnknown, 0, 2, true, StatusUp, 0, EventNone},
		{"unknown stays unknown on first failure", StatusUnknown, 0, 2, false, StatusUnknown, 1, EventNone},
		{"unknown -> down on threshold failure", StatusUnknown, 1, 2, false, StatusDown, 2, EventOpened},
		{"up stays up on single failure", StatusUp, 0, 2, false, StatusUp, 1, EventNone},
		{"up -> down on threshold failure", StatusUp, 1, 2, false, StatusDown, 2, EventOpened},
		{"down stays down without duplicate event", StatusDown, 2, 2, false, StatusDown, 3, EventNone},
		{"down -> up emits resolved", StatusDown, 3, 2, true, StatusUp, 0, EventResolved},
		{"up resets transient failures", StatusUp, 1, 2, true, StatusUp, 0, EventNone},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotStatus, gotFailures, gotEvent := ComputeTransition(tc.status, tc.failures, tc.threshold, tc.checkOK)
			if gotStatus != tc.wantStatus || gotFailures != tc.wantFailures || gotEvent != tc.wantEvent {
				t.Fatalf("got (%s, %d, %q), want (%s, %d, %q)",
					gotStatus, gotFailures, gotEvent, tc.wantStatus, tc.wantFailures, tc.wantEvent)
			}
		})
	}
}
