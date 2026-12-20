package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

const (
	defaultListChecksLimit = 50
	maxListChecksLimit     = 200
)

func (s *Store) RecordCheckResult(ctx context.Context, monitorID int64, res domain.CheckResult) (domain.CheckTransition, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CheckTransition{}, err
	}
	defer func() {
		_ = tx.Rollback(context.WithoutCancel(ctx))
	}()

	const lockQuery = `
SELECT id, user_id, name, url, interval_sec, timeout_ms, expected_status,
       failure_threshold, webhook_url, is_active, is_public, status,
       consecutive_failures, last_checked_at, next_check_at, created_at, updated_at
FROM monitors
WHERE id = $1
FOR UPDATE`

	m, err := scanMonitor(tx.QueryRow(ctx, lockQuery, monitorID))
	if err != nil {
		return domain.CheckTransition{}, mapError(err)
	}

	checkedAt := res.CheckedAt
	if checkedAt.IsZero() {
		checkedAt = time.Now().UTC()
	}

	const insertCheckSQL = `
INSERT INTO check_results (monitor_id, ok, status_code, latency_ms, error_message, checked_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, checked_at`

	storedCheck := res
	storedCheck.MonitorID = monitorID
	err = tx.QueryRow(ctx, insertCheckSQL,
		monitorID, res.OK, res.StatusCode, res.LatencyMS, res.ErrorMessage, checkedAt,
	).Scan(&storedCheck.ID, &storedCheck.CheckedAt)
	if err != nil {
		return domain.CheckTransition{}, mapError(err)
	}

	nextStatus, nextFailures, eventKind := domain.ComputeTransition(
		m.Status, m.ConsecutiveFailures, m.FailureThreshold, res.OK,
	)

	var incident *domain.Incident
	switch eventKind {
	case domain.EventOpened:
		initialErr := ""
		if res.ErrorMessage != nil {
			initialErr = *res.ErrorMessage
		}
		const openIncidentSQL = `
INSERT INTO incidents (monitor_id, started_at, initial_error)
VALUES ($1, $2, $3)
RETURNING id, monitor_id, started_at, resolved_at, initial_error`
		var inc domain.Incident
		err = tx.QueryRow(ctx, openIncidentSQL, monitorID, storedCheck.CheckedAt, initialErr).Scan(
			&inc.ID, &inc.MonitorID, &inc.StartedAt, &inc.ResolvedAt, &inc.InitialError,
		)
		if err != nil {
			return domain.CheckTransition{}, mapError(err)
		}
		inc.MonitorName = m.Name
		incident = &inc
	case domain.EventResolved:
		const resolveIncidentSQL = `
UPDATE incidents
SET resolved_at = $2
WHERE monitor_id = $1 AND resolved_at IS NULL
RETURNING id, monitor_id, started_at, resolved_at, initial_error`
		var inc domain.Incident
		err = tx.QueryRow(ctx, resolveIncidentSQL, monitorID, storedCheck.CheckedAt).Scan(
			&inc.ID, &inc.MonitorID, &inc.StartedAt, &inc.ResolvedAt, &inc.InitialError,
		)
		if err == nil {
			inc.MonitorName = m.Name
			incident = &inc
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return domain.CheckTransition{}, mapError(err)
		}
	}

	nextCheckAt := storedCheck.CheckedAt.Add(time.Duration(m.IntervalSec) * time.Second)
	const updateMonitorSQL = `
UPDATE monitors
SET status = $2,
    consecutive_failures = $3,
    last_checked_at = $4,
    next_check_at = $5,
    updated_at = NOW()
WHERE id = $1
RETURNING id, user_id, name, url, interval_sec, timeout_ms, expected_status,
          failure_threshold, webhook_url, is_active, is_public, status,
          consecutive_failures, last_checked_at, next_check_at, created_at, updated_at`

	updatedMonitor, err := scanMonitor(tx.QueryRow(ctx, updateMonitorSQL,
		monitorID, nextStatus, nextFailures, storedCheck.CheckedAt, nextCheckAt,
	))
	if err != nil {
		return domain.CheckTransition{}, mapError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.CheckTransition{}, err
	}

	return domain.CheckTransition{
		Monitor:   updatedMonitor,
		Check:     storedCheck,
		EventKind: eventKind,
		Incident:  incident,
	}, nil
}

func (s *Store) ListChecks(ctx context.Context, userID, monitorID int64, limit int) ([]domain.CheckResult, error) {
	if limit <= 0 {
		limit = defaultListChecksLimit
	}
	if limit > maxListChecksLimit {
		limit = maxListChecksLimit
	}

	var exists bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM monitors WHERE id = $1 AND user_id = $2)", monitorID, userID).Scan(&exists); err != nil {
		return nil, mapError(err)
	}
	if !exists {
		return nil, domain.ErrNotFound
	}

	const query = `
SELECT id, monitor_id, ok, status_code, latency_ms, error_message, checked_at
FROM check_results
WHERE monitor_id = $1
ORDER BY checked_at DESC
LIMIT $2`

	rows, err := s.pool.Query(ctx, query, monitorID, limit)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()

	results := make([]domain.CheckResult, 0)
	for rows.Next() {
		var cr domain.CheckResult
		if err := rows.Scan(&cr.ID, &cr.MonitorID, &cr.OK, &cr.StatusCode, &cr.LatencyMS, &cr.ErrorMessage, &cr.CheckedAt); err != nil {
			return nil, err
		}
		results = append(results, cr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}
