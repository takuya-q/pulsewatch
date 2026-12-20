package domain

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"

	"github.com/takuya-q/pulsewatch/internal/netguard"
)

const (
	defaultIntervalSec      = 60
	defaultTimeoutMS        = 5000
	defaultExpectedStatus   = 200
	defaultFailureThreshold = 2

	minIntervalSec      = 10
	maxIntervalSec      = 3600
	minTimeoutMS        = 500
	maxTimeoutMS        = 30000
	minExpectedStatus   = 100
	maxExpectedStatus   = 599
	minFailureThreshold = 1
	maxFailureThreshold = 10
	maxNameLen          = 120
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$`)

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func ValidateEmail(email string) error {
	normalized := NormalizeEmail(email)
	if normalized == "" {
		return fmt.Errorf("%w: email is required", ErrValidation)
	}
	addr, err := mail.ParseAddress(normalized)
	if err != nil || addr.Address != normalized {
		return fmt.Errorf("%w: invalid email address", ErrValidation)
	}
	return nil
}

func ValidateSlug(slug string) error {
	if !slugRe.MatchString(slug) {
		return fmt.Errorf("%w: status_slug must be 3-50 lowercase alphanumeric characters or hyphens", ErrValidation)
	}
	return nil
}

func ApplyCreateDefaults(in *CreateMonitorInput) {
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimSpace(in.URL)
	if in.IntervalSec == 0 {
		in.IntervalSec = defaultIntervalSec
	}
	if in.TimeoutMS == 0 {
		in.TimeoutMS = defaultTimeoutMS
	}
	if in.ExpectedStatus == 0 {
		in.ExpectedStatus = defaultExpectedStatus
	}
	if in.FailureThreshold == 0 {
		in.FailureThreshold = defaultFailureThreshold
	}
	if in.WebhookURL != nil {
		trimmed := strings.TrimSpace(*in.WebhookURL)
		if trimmed == "" {
			in.WebhookURL = nil
		} else {
			in.WebhookURL = &trimmed
		}
	}
	if in.IsActive == nil {
		v := true
		in.IsActive = &v
	}
	if in.IsPublic == nil {
		v := true
		in.IsPublic = &v
	}
}

func ValidateCreateMonitor(in CreateMonitorInput, allowPrivateIPs bool) error {
	if err := validateName(in.Name); err != nil {
		return err
	}
	if _, err := netguard.ValidateURL(in.URL, allowPrivateIPs); err != nil {
		return fmt.Errorf("%w: monitor url: %v", ErrValidation, err)
	}
	if err := validateInterval(in.IntervalSec); err != nil {
		return err
	}
	if err := validateTimeout(in.TimeoutMS); err != nil {
		return err
	}
	if err := validateExpectedStatus(in.ExpectedStatus); err != nil {
		return err
	}
	if err := validateFailureThreshold(in.FailureThreshold); err != nil {
		return err
	}
	if in.WebhookURL != nil && *in.WebhookURL != "" {
		if _, err := netguard.ValidateURL(*in.WebhookURL, allowPrivateIPs); err != nil {
			return fmt.Errorf("%w: webhook_url: %v", ErrValidation, err)
		}
	}
	return nil
}

func ValidateUpdateMonitor(in UpdateMonitorInput, allowPrivateIPs bool) error {
	if in.Name != nil {
		if err := validateName(strings.TrimSpace(*in.Name)); err != nil {
			return err
		}
	}
	if in.URL != nil {
		if _, err := netguard.ValidateURL(*in.URL, allowPrivateIPs); err != nil {
			return fmt.Errorf("%w: monitor url: %v", ErrValidation, err)
		}
	}
	if in.IntervalSec != nil {
		if err := validateInterval(*in.IntervalSec); err != nil {
			return err
		}
	}
	if in.TimeoutMS != nil {
		if err := validateTimeout(*in.TimeoutMS); err != nil {
			return err
		}
	}
	if in.ExpectedStatus != nil {
		if err := validateExpectedStatus(*in.ExpectedStatus); err != nil {
			return err
		}
	}
	if in.FailureThreshold != nil {
		if err := validateFailureThreshold(*in.FailureThreshold); err != nil {
			return err
		}
	}
	if in.WebhookURL != nil {
		trimmed := strings.TrimSpace(*in.WebhookURL)
		if trimmed != "" {
			if _, err := netguard.ValidateURL(trimmed, allowPrivateIPs); err != nil {
				return fmt.Errorf("%w: webhook_url: %v", ErrValidation, err)
			}
		}
	}
	return nil
}

func ComputeTransition(currentStatus MonitorStatus, consecutiveFailures, threshold int, checkOK bool) (MonitorStatus, int, IncidentEventKind) {
	if checkOK {
		if currentStatus == StatusDown {
			return StatusUp, 0, EventResolved
		}
		return StatusUp, 0, EventNone
	}

	nextFailures := consecutiveFailures + 1
	if nextFailures >= threshold {
		if currentStatus != StatusDown {
			return StatusDown, nextFailures, EventOpened
		}
		return StatusDown, nextFailures, EventNone
	}
	return currentStatus, nextFailures, EventNone
}

func validateName(name string) error {
	if name == "" || len(name) > maxNameLen {
		return fmt.Errorf("%w: name must be between 1 and %d characters", ErrValidation, maxNameLen)
	}
	return nil
}

func validateInterval(v int) error {
	if v < minIntervalSec || v > maxIntervalSec {
		return fmt.Errorf("%w: interval_sec must be between %d and %d", ErrValidation, minIntervalSec, maxIntervalSec)
	}
	return nil
}

func validateTimeout(v int) error {
	if v < minTimeoutMS || v > maxTimeoutMS {
		return fmt.Errorf("%w: timeout_ms must be between %d and %d", ErrValidation, minTimeoutMS, maxTimeoutMS)
	}
	return nil
}

func validateExpectedStatus(v int) error {
	if v < minExpectedStatus || v > maxExpectedStatus {
		return fmt.Errorf("%w: expected_status must be between %d and %d", ErrValidation, minExpectedStatus, maxExpectedStatus)
	}
	return nil
}

func validateFailureThreshold(v int) error {
	if v < minFailureThreshold || v > maxFailureThreshold {
		return fmt.Errorf("%w: failure_threshold must be between %d and %d", ErrValidation, minFailureThreshold, maxFailureThreshold)
	}
	return nil
}
