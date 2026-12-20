package postgres

import (
	"context"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

const (
	defaultListIncidentsLimit = 20
	maxListIncidentsLimit     = 100
)

func (s *Store) ListIncidents(ctx context.Context, userID, monitorID int64, limit int) ([]domain.Incident, error) {
	if limit <= 0 {
		limit = defaultListIncidentsLimit
	}
	if limit > maxListIncidentsLimit {
		limit = maxListIncidentsLimit
	}

	var exists bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM monitors WHERE id = $1 AND user_id = $2)", monitorID, userID).Scan(&exists); err != nil {
		return nil, mapError(err)
	}
	if !exists {
		return nil, domain.ErrNotFound
	}

	const query = `
SELECT i.id, i.monitor_id, m.name, i.started_at, i.resolved_at, i.initial_error
FROM incidents i
JOIN monitors m ON m.id = i.monitor_id
WHERE i.monitor_id = $1
ORDER BY i.started_at DESC
LIMIT $2`

	rows, err := s.pool.Query(ctx, query, monitorID, limit)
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
