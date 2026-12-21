package checker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

const (
	defaultWorkerCount = 8
	queueMultiplier    = 4
	recordTimeout      = 3 * time.Second
)

type MonitorStore interface {
	ListDueMonitors(ctx context.Context, limit int) ([]domain.Monitor, error)
	RecordCheckResult(ctx context.Context, monitorID int64, res domain.CheckResult) (domain.CheckTransition, error)
}

type Notifier interface {
	Notify(ctx context.Context, transition domain.CheckTransition)
}

type jobItem struct {
	monitor domain.Monitor
	onDone  func()
}

type Pool struct {
	prober      Prober
	store       MonitorStore
	notifier    Notifier
	logger      *slog.Logger
	jobs        chan jobItem
	wg          sync.WaitGroup
	stopMu      sync.Mutex
	closed      bool
	workerCount int
}

func NewPool(prober Prober, store MonitorStore, notifier Notifier, workerCount int, logger *slog.Logger) *Pool {
	if workerCount <= 0 {
		workerCount = defaultWorkerCount
	}
	return NewPoolWithQueueSize(prober, store, notifier, workerCount, workerCount*queueMultiplier, logger)
}

func NewPoolWithQueueSize(prober Prober, store MonitorStore, notifier Notifier, workerCount, queueSize int, logger *slog.Logger) *Pool {
	if workerCount <= 0 {
		workerCount = defaultWorkerCount
	}
	if queueSize <= 0 {
		queueSize = workerCount * queueMultiplier
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Pool{
		prober:      prober,
		store:       store,
		notifier:    notifier,
		logger:      logger,
		jobs:        make(chan jobItem, queueSize),
		workerCount: workerCount,
	}
}

func (p *Pool) Start(ctx context.Context) {
	for i := 0; i < p.workerCount; i++ {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for job := range p.jobs {
				p.processJob(ctx, job)
			}
		}()
	}
}

func (p *Pool) TryEnqueue(m domain.Monitor, onDone func()) bool {
	p.stopMu.Lock()
	defer p.stopMu.Unlock()

	if p.closed {
		return false
	}
	select {
	case p.jobs <- jobItem{monitor: m, onDone: onDone}:
		return true
	default:
		return false
	}
}

func (p *Pool) Close() {
	p.stopMu.Lock()
	defer p.stopMu.Unlock()

	if !p.closed {
		p.closed = true
		close(p.jobs)
	}
}

func (p *Pool) Wait() {
	p.wg.Wait()
}

func (p *Pool) processJob(ctx context.Context, job jobItem) {
	defer func() {
		if job.onDone != nil {
			job.onDone()
		}
	}()

	if ctx.Err() != nil {
		return
	}

	res := p.prober.Probe(ctx, job.monitor)
	if ctx.Err() != nil && !res.OK {
		p.logger.Debug("probe aborted during shutdown, skipping result", "monitor_id", job.monitor.ID)
		return
	}

	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()

	transition, err := p.store.RecordCheckResult(recordCtx, job.monitor.ID, res)
	if err != nil {
		p.logger.Error("failed to record check result", "monitor_id", job.monitor.ID, "error", err)
		return
	}

	if transition.EventKind != domain.EventNone && p.notifier != nil {
		p.notifier.Notify(recordCtx, transition)
	}
}
