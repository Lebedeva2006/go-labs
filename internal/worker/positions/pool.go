package positions

import (
	"context"
	"log/slog"
	"sync"
	"time"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
)

type Pool struct {
	queue   *Queue
	push    pusher
	workers int
	timeout time.Duration
	log     *slog.Logger
	wg      sync.WaitGroup
}

func NewPool(q *Queue, push pusher, workers int, timeout time.Duration, log *slog.Logger) *Pool {
	return &Pool{queue: q, push: push, workers: workers, timeout: timeout, log: log}
}

func (p *Pool) Start() {
	for i := 0; i < p.workers; i++ {
		p.wg.Add(1)
		go p.worker()
	}
}

func (p *Pool) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Pool) worker() {
	defer p.wg.Done()
	for t := range p.queue.ch {
		if !p.queue.claim(t.ID) {
			continue
		}
		p.handle(t)
	}
}

func (p *Pool) handle(t domain.StaleTrip) {
	ctx, cancel := context.WithTimeout(context.Background(), p.timeout)
	defer cancel()
	if err := p.push.RequestPosition(ctx, t.ID, t.DriverID); err != nil {
		p.log.WarnContext(ctx, "position request failed", "trip_id", t.ID.String(), "error", err)
	}
}
