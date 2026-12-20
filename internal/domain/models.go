package domain

import "time"

type MonitorStatus string

const (
	StatusUnknown MonitorStatus = "unknown"
	StatusUp      MonitorStatus = "up"
	StatusDown    MonitorStatus = "down"
)

type IncidentEventKind string

const (
	EventNone     IncidentEventKind = ""
	EventOpened   IncidentEventKind = "incident.opened"
	EventResolved IncidentEventKind = "incident.resolved"
)

type User struct {
	ID           int64     `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	StatusSlug   string    `json:"status_slug"`
	CreatedAt    time.Time `json:"created_at"`
}

type Monitor struct {
	ID                  int64         `json:"id"`
	UserID              int64         `json:"user_id"`
	Name                string        `json:"name"`
	URL                 string        `json:"url"`
	IntervalSec         int           `json:"interval_sec"`
	TimeoutMS           int           `json:"timeout_ms"`
	ExpectedStatus      int           `json:"expected_status"`
	FailureThreshold    int           `json:"failure_threshold"`
	WebhookURL          *string       `json:"webhook_url,omitempty"`
	IsActive            bool          `json:"is_active"`
	IsPublic            bool          `json:"is_public"`
	Status              MonitorStatus `json:"status"`
	ConsecutiveFailures int           `json:"consecutive_failures"`
	LastCheckedAt       *time.Time    `json:"last_checked_at,omitempty"`
	NextCheckAt         time.Time     `json:"next_check_at"`
	CreatedAt           time.Time     `json:"created_at"`
	UpdatedAt           time.Time     `json:"updated_at"`
}

type MonitorSummary struct {
	Monitor
	Uptime24h     float64 `json:"uptime_24h"`
	LastLatencyMS *int    `json:"last_latency_ms,omitempty"`
	AvgLatencyMS  *int    `json:"avg_latency_ms,omitempty"`
	P95LatencyMS  *int    `json:"p95_latency_ms,omitempty"`
}

type CheckResult struct {
	ID           int64     `json:"id"`
	MonitorID    int64     `json:"monitor_id"`
	OK           bool      `json:"ok"`
	StatusCode   *int      `json:"status_code,omitempty"`
	LatencyMS    int       `json:"latency_ms"`
	ErrorMessage *string   `json:"error_message,omitempty"`
	CheckedAt    time.Time `json:"checked_at"`
}

type Incident struct {
	ID           int64      `json:"id"`
	MonitorID    int64      `json:"monitor_id"`
	MonitorName  string     `json:"monitor_name,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	ResolvedAt   *time.Time `json:"resolved_at,omitempty"`
	InitialError string     `json:"initial_error"`
}

type CheckTransition struct {
	Monitor   Monitor
	Check     CheckResult
	EventKind IncidentEventKind
	Incident  *Incident
}

type CreateMonitorInput struct {
	Name             string  `json:"name"`
	URL              string  `json:"url"`
	IntervalSec      int     `json:"interval_sec"`
	TimeoutMS        int     `json:"timeout_ms"`
	ExpectedStatus   int     `json:"expected_status"`
	FailureThreshold int     `json:"failure_threshold"`
	WebhookURL       *string `json:"webhook_url"`
	IsActive         *bool   `json:"is_active"`
	IsPublic         *bool   `json:"is_public"`
}

type UpdateMonitorInput struct {
	Name             *string `json:"name"`
	URL              *string `json:"url"`
	IntervalSec      *int    `json:"interval_sec"`
	TimeoutMS        *int    `json:"timeout_ms"`
	ExpectedStatus   *int    `json:"expected_status"`
	FailureThreshold *int    `json:"failure_threshold"`
	WebhookURL       *string `json:"webhook_url"`
	IsActive         *bool   `json:"is_active"`
	IsPublic         *bool   `json:"is_public"`
}

type PublicCheckBar struct {
	OK        bool      `json:"ok"`
	LatencyMS int       `json:"latency_ms"`
	CheckedAt time.Time `json:"checked_at"`
}

type PublicMonitorStatus struct {
	ID            int64            `json:"id"`
	Name          string           `json:"name"`
	URL           string           `json:"url"`
	Status        MonitorStatus    `json:"status"`
	Uptime24h     float64          `json:"uptime_24h"`
	LastCheckedAt *time.Time       `json:"last_checked_at,omitempty"`
	RecentChecks  []PublicCheckBar `json:"recent_checks"`
}

type PublicStatusPage struct {
	Slug          string                `json:"slug"`
	OverallStatus string                `json:"overall_status"`
	UpdatedAt     time.Time             `json:"updated_at"`
	Monitors      []PublicMonitorStatus `json:"monitors"`
	Incidents     []Incident            `json:"incidents"`
}
