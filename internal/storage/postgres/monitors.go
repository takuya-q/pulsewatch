package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

const (
	publicCheckBarsLimit  = 30
	publicIncidentsLimit  = 15
	defaultMaxDueMonitors = 100
)

func scanMonitor(row pgx.Row) (domain.Monitor, error) {
	var m domain.Monitor
	err := row.Scan(
		&m.ID,
		&m.UserID,
		&m.Name,
		&m.URL,
		&m.IntervalSec,
		&m.TimeoutMS,
		&m.ExpectedStatus,
		&m.FailureThreshold,
		&m.WebhookURL,
		&m.IsActive,
		&m.IsPublic,
		&m.Status,
		&m.ConsecutiveFailures,
		&m.LastCheckedAt,
		&m.NextCheckAt,
		&m.CreatedAt,
		&m.UpdatedAt,
	)
	return m, err
}

func (s *Store) CreateMonitor(ctx context.Context, userID int64, in domain.CreateMonitorInput) (domain.Monitor, error) {
	const query = `
INSERT INTO monitors (
    user_id, name, url, interval_sec, timeout_ms, expected_status,
    failure_threshold, webhook_url, is_active, is_public
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, user_id, name, url, interval_sec, timeout_ms, expected_status,
          failure_threshold, webhook_url, is_active, is_public, status,
          consecutive_failures, last_checked_at, next_check_at, created_at, updated_at`

	isActive := true
	if in.IsActive != nil {
		isActive = *in.IsActive
	}
	isPublic := true
	if in.IsPublic != nil {
		isPublic = *in.IsPublic
	}

	m, err := scanMonitor(s.pool.QueryRow(ctx, query,
		userID, in.Name, in.URL, in.IntervalSec, in.TimeoutMS, in.ExpectedStatus,
		in.FailureThreshold, in.WebhookURL, isActive, isPublic,
	))
	if err != nil {
		return domain.Monitor{}, mapError(err)
	}
	return m, nil
}

func (s *Store) ListMonitorsByUser(ctx context.Context, userID int64) ([]domain.MonitorSummary, error) {
	const query = `
SELECT m.id, m.user_id, m.name, m.url, m.interval_sec, m.timeout_ms, m.expected_status,
       m.failure_threshold, m.webhook_url, m.is_active, m.is_public, m.status,
       m.consecutive_failures, m.last_checked_at, m.next_check_at, m.created_at, m.updated_at,
       COALESCE(stats.uptime_24h, 0.0),
       latest.latency_ms
FROM monitors m
LEFT JOIN LATERAL (
    SELECT (COUNT(*) FILTER (WHERE ok)::float8 / NULLIF(COUNT(*), 0)::float8) * 100.0 AS uptime_24h
    FROM check_results cr
    WHERE cr.monitor_id = m.id AND cr.checked_at >= NOW() - INTERVAL '24 hours'
) stats ON TRUE
LEFT JOIN LATERAL (
    SELECT cr.latency_ms
    FROM check_results cr
    WHERE cr.monitor_id = m.id
    ORDER BY cr.checked_at DESC
    LIMIT 1
) latest ON TRUE
WHERE m.user_id = $1
ORDER BY m.id ASC`

	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	summaries := make([]domain.MonitorSummary, 0)
	for rows.Next() {
		var ms domain.MonitorSummary
		if err := rows.Scan(
			&ms.ID, &ms.UserID, &ms.Name, &ms.URL, &ms.IntervalSec, &ms.TimeoutMS, &ms.ExpectedStatus,
			&ms.FailureThreshold, &ms.WebhookURL, &ms.IsActive, &ms.IsPublic, &ms.Status,
			&ms.ConsecutiveFailures, &ms.LastCheckedAt, &ms.NextCheckAt, &ms.CreatedAt, &ms.UpdatedAt,
			&ms.Uptime24h, &ms.LastLatencyMS,
		); err != nil {
			return nil, err
		}
		summaries = append(summaries, ms)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return summaries, nil
}

func (s *Store) GetMonitorByID(ctx context.Context, userID, monitorID int64) (domain.MonitorSummary, error) {
	const query = `
SELECT m.id, m.user_id, m.name, m.url, m.interval_sec, m.timeout_ms, m.expected_status,
       m.failure_threshold, m.webhook_url, m.is_active, m.is_public, m.status,
       m.consecutive_failures, m.last_checked_at, m.next_check_at, m.created_at, m.updated_at,
       COALESCE(stats.uptime_24h, 0.0),
       latest.latency_ms,
       stats.avg_latency_ms,
       stats.p95_latency_ms
FROM monitors m
LEFT JOIN LATERAL (
    SELECT (COUNT(*) FILTER (WHERE ok)::float8 / NULLIF(COUNT(*), 0)::float8) * 100.0 AS uptime_24h,
           ROUND(AVG(latency_ms))::int AS avg_latency_ms,
           ROUND(PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY latency_ms))::int AS p95_latency_ms
    FROM check_results cr
    WHERE cr.monitor_id = m.id AND cr.checked_at >= NOW() - INTERVAL '24 hours'
) stats ON TRUE
LEFT JOIN LATERAL (
    SELECT cr.latency_ms
    FROM check_results cr
    WHERE cr.monitor_id = m.id
    ORDER BY cr.checked_at DESC
    LIMIT 1
) latest ON TRUE
WHERE m.id = $1 AND m.user_id = $2`

	var ms domain.MonitorSummary
	err := s.pool.QueryRow(ctx, query, monitorID, userID).Scan(
		&ms.ID, &ms.UserID, &ms.Name, &ms.URL, &ms.IntervalSec, &ms.TimeoutMS, &ms.ExpectedStatus,
		&ms.FailureThreshold, &ms.WebhookURL, &ms.IsActive, &ms.IsPublic, &ms.Status,
		&ms.ConsecutiveFailures, &ms.LastCheckedAt, &ms.NextCheckAt, &ms.CreatedAt, &ms.UpdatedAt,
		&ms.Uptime24h, &ms.LastLatencyMS, &ms.AvgLatencyMS, &ms.P95LatencyMS,
	)
	if err != nil {
		return domain.MonitorSummary{}, mapError(err)
	}
	return ms, nil
}

func (s *Store) UpdateMonitor(ctx context.Context, userID, monitorID int64, in domain.UpdateMonitorInput) (domain.Monitor, error) {
	setClauses := make([]string, 0, 9)
	args := make([]any, 0, 11)
	argIdx := 1

	addSet := func(expr string, val any) {
		setClauses = append(setClauses, fmt.Sprintf("%s = $%d", expr, argIdx))
		args = append(args, val)
		argIdx++
	}

	if in.Name != nil {
		addSet("name", strings.TrimSpace(*in.Name))
	}
	if in.URL != nil {
		addSet("url", strings.TrimSpace(*in.URL))
	}
	if in.IntervalSec != nil {
		addSet("interval_sec", *in.IntervalSec)
	}
	if in.TimeoutMS != nil {
		addSet("timeout_ms", *in.TimeoutMS)
	}
	if in.ExpectedStatus != nil {
		addSet("expected_status", *in.ExpectedStatus)
	}
	if in.FailureThreshold != nil {
		addSet("failure_threshold", *in.FailureThreshold)
	}
	if in.WebhookURL != nil {
		trimmed := strings.TrimSpace(*in.WebhookURL)
		if trimmed == "" {
			addSet("webhook_url", nil)
		} else {
			addSet("webhook_url", trimmed)
		}
	}
	if in.IsActive != nil {
		addSet("is_active", *in.IsActive)
	}
	if in.IsPublic != nil {
		addSet("is_public", *in.IsPublic)
	}

	if len(setClauses) == 0 {
		const fetchSQL = `
SELECT id, user_id, name, url, interval_sec, timeout_ms, expected_status,
       failure_threshold, webhook_url, is_active, is_public, status,
       consecutive_failures, last_checked_at, next_check_at, created_at, updated_at
FROM monitors
WHERE id = $1 AND user_id = $2`
		m, err := scanMonitor(s.pool.QueryRow(ctx, fetchSQL, monitorID, userID))
		if err != nil {
			return domain.Monitor{}, mapError(err)
		}
		return m, nil
	}

	setClauses = append(setClauses, "updated_at = NOW()")
	args = append(args, monitorID, userID)

	query := fmt.Sprintf(`
UPDATE monitors
SET %s
WHERE id = $%d AND user_id = $%d
RETURNING id, user_id, name, url, interval_sec, timeout_ms, expected_status,
          failure_threshold, webhook_url, is_active, is_public, status,
          consecutive_failures, last_checked_at, next_check_at, created_at, updated_at`,
		strings.Join(setClauses, ", "), argIdx, argIdx+1,
	)

	m, err := scanMonitor(s.pool.QueryRow(ctx, query, args...))
	if err != nil {
		return domain.Monitor{}, mapError(err)
	}
	return m, nil
}

func (s *Store) DeleteMonitor(ctx context.Context, userID, monitorID int64) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM monitors WHERE id = $1 AND user_id = $2", monitorID, userID)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListDueMonitors(ctx context.Context, limit int) ([]domain.Monitor, error) {
	if limit <= 0 {
		limit = defaultMaxDueMonitors
	}
	const query = `
SELECT id, user_id, name, url, interval_sec, timeout_ms, expected_status,
       failure_threshold, webhook_url, is_active, is_public, status,
       consecutive_failures, last_checked_at, next_check_at, created_at, updated_at
FROM monitors
WHERE is_active = TRUE AND next_check_at <= NOW()
ORDER BY next_check_at ASC
LIMIT $1`

	rows, err := s.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	monitors := make([]domain.Monitor, 0)
	for rows.Next() {
		var m domain.Monitor
		if err := rows.Scan(
			&m.ID, &m.UserID, &m.Name, &m.URL, &m.IntervalSec, &m.TimeoutMS, &m.ExpectedStatus,
			&m.FailureThreshold, &m.WebhookURL, &m.IsActive, &m.IsPublic, &m.Status,
			&m.ConsecutiveFailures, &m.LastCheckedAt, &m.NextCheckAt, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return nil, err
		}
		monitors = append(monitors, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return monitors, nil
}

func (s *Store) GetPublicStatus(ctx context.Context, slug string) (domain.PublicStatusPage, error) {
	user, err := s.GetUserByStatusSlug(ctx, slug)
	if err != nil {
		return domain.PublicStatusPage{}, err
	}

	const monitorsQuery = `
SELECT m.id, m.name, m.url, m.status, m.last_checked_at,
       COALESCE(stats.uptime_24h, 0.0)
FROM monitors m
LEFT JOIN LATERAL (
    SELECT (COUNT(*) FILTER (WHERE ok)::float8 / NULLIF(COUNT(*), 0)::float8) * 100.0 AS uptime_24h
    FROM check_results cr
    WHERE cr.monitor_id = m.id AND cr.checked_at >= NOW() - INTERVAL '24 hours'
) stats ON TRUE
WHERE m.user_id = $1 AND m.is_public = TRUE AND m.is_active = TRUE
ORDER BY m.id ASC`

	rows, err := s.pool.Query(ctx, monitorsQuery, user.ID)
	if err != nil {
		return domain.PublicStatusPage{}, mapError(err)
	}
	defer rows.Close()

	monitors := make([]domain.PublicMonitorStatus, 0)
	monitorIDs := make([]int64, 0)
	downCount := 0

	for rows.Next() {
		var pm domain.PublicMonitorStatus
		if err := rows.Scan(&pm.ID, &pm.Name, &pm.URL, &pm.Status, &pm.LastCheckedAt, &pm.Uptime24h); err != nil {
			return domain.PublicStatusPage{}, err
		}
		pm.RecentChecks = make([]domain.PublicCheckBar, 0)
		if pm.Status == domain.StatusDown {
			downCount++
		}
		monitors = append(monitors, pm)
		monitorIDs = append(monitorIDs, pm.ID)
	}
	if err := rows.Err(); err != nil {
		return domain.PublicStatusPage{}, err
	}

	overall := "operational"
	if len(monitors) > 0 && downCount == len(monitors) {
		overall = "major_outage"
	} else if downCount > 0 {
		overall = "degraded"
	}

	incidents := make([]domain.Incident, 0)
	if len(monitorIDs) > 0 {
		if err := s.populateRecentBars(ctx, monitors, monitorIDs); err != nil {
			return domain.PublicStatusPage{}, err
		}
		incidents, err = s.listPublicIncidents(ctx, monitorIDs)
		if err != nil {
			return domain.PublicStatusPage{}, err
		}
	}

	return domain.PublicStatusPage{
		Slug:          user.StatusSlug,
		OverallStatus: overall,
		UpdatedAt:     time.Now().UTC(),
		Monitors:      monitors,
		Incidents:     incidents,
	}, nil
}

func (s *Store) populateRecentBars(ctx context.Context, monitors []domain.PublicMonitorStatus, monitorIDs []int64) error {
	const barsQuery = `
SELECT monitor_id, ok, latency_ms, checked_at
FROM (
    SELECT monitor_id, ok, latency_ms, checked_at,
           ROW_NUMBER() OVER (PARTITION BY monitor_id ORDER BY checked_at DESC) AS rn
    FROM check_results
    WHERE monitor_id = ANY($1)
) ranked
WHERE rn <= $2
ORDER BY monitor_id ASC, checked_at ASC`

	rows, err := s.pool.Query(ctx, barsQuery, monitorIDs, publicCheckBarsLimit)
	if err != nil {
		return mapError(err)
	}
	defer rows.Close()

	idxByID := make(map[int64]int, len(monitors))
	for i := range monitors {
		idxByID[monitors[i].ID] = i
	}

	for rows.Next() {
		var monitorID int64
		var bar domain.PublicCheckBar
		if err := rows.Scan(&monitorID, &bar.OK, &bar.LatencyMS, &bar.CheckedAt); err != nil {
			return err
		}
		if idx, ok := idxByID[monitorID]; ok {
			monitors[idx].RecentChecks = append(monitors[idx].RecentChecks, bar)
		}
	}
	return rows.Err()
}

func (s *Store) listPublicIncidents(ctx context.Context, monitorIDs []int64) ([]domain.Incident, error) {
	const incQuery = `
SELECT i.id, i.monitor_id, m.name, i.started_at, i.resolved_at, i.initial_error
FROM incidents i
JOIN monitors m ON m.id = i.monitor_id
WHERE i.monitor_id = ANY($1)
ORDER BY i.started_at DESC
LIMIT $2`

	rows, err := s.pool.Query(ctx, incQuery, monitorIDs, publicIncidentsLimit)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	incidents := make([]domain.Incident, 0)
	for rows.Next() {
		var inc domain.Incident
		if err := rows.Scan(&inc.ID, &inc.MonitorID, &inc.MonitorName, &inc.StartedAt, &inc.ResolvedAt, &inc.InitialError); err != nil {
			return nil, err
		}
		incidents = append(incidents, inc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return incidents, nil
}
