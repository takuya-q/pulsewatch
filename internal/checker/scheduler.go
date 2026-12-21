package checker

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	defaultTickInterval = 2 * time.Second
	defaultBatchLimit   = 100
)

type Scheduler struct {
	store        MonitorStore
	pool         *Pool
	tickInterval time.Duration
	batchLimit   int
	logger       *slog.Logger
	mu           sync.Mutex
	inFlight     map[int64]struct{}
}

func NewScheduler(store MonitorStore, pool *Pool, tickInterval time.Duration, logger *slog.Logger) *Scheduler {
	if tickInterval <= 0 {
		tickInterval = defaultTickInterval
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{
		store:        store,
		pool:         pool,
		tickInterval: tickInterval,
		batchLimit:   defaultBatchLimit,
		logger:       logger,
		inFlight:     make(map[int64]struct{}),
	}
}

func (s *Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.tickInterval)
	defer ticker.Stop()

	s.dispatchOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			s.pool.Close()
			return
		case <-ticker.C:
			s.dispatchOnce(ctx)
		}
	}
}

func (s *Scheduler) dispatchOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}

	monitors, err := s.store.ListDueMonitors(ctx, s.batchLimit)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("failed to list due monitors", "error", err)
		}
		return
	}

	for _, m := range monitors {
		if !s.tryMarkInFlight(m.ID) {
			continue
		}
		monitorID := m.ID
		if !s.pool.TryEnqueue(m, func() { s.releaseInFlight(monitorID) }) {
			s.releaseInFlight(monitorID)
			s.logger.Warn("worker pool queue is full, deferring monitor check", "monitor_id", monitorID)
		}
	}
}

func (s *Scheduler) tryMarkInFlight(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.inFlight[id]; exists {
		return false
	}
	s.inFlight[id] = struct{}{}
	return true
}

func (s *Scheduler) releaseInFlight(id int64) {
	s.mu.Lock()
	delete(s.inFlight, id)
	s.mu.Unlock()
}

func (s *Scheduler) InFlightCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.inFlight)
}
