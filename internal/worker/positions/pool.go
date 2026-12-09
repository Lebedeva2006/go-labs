package positions

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type Pool struct {
	queue   *Queue
	push    pusher
	workers int
	timeout time.Duration
	log     *slog.Logger
	wg      sync.WaitGroup
	m       metrics
}

func NewPool(q *Queue, push pusher, workers int, timeout time.Duration, log *slog.Logger, m metrics) *Pool {
	return &Pool{queue: q, push: push, workers: workers, timeout: timeout, log: log, m: m}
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

func (p *Pool) handle(t task) {
	ctx, cancel := context.WithTimeout(context.Background(), p.timeout)
	defer cancel()

	ctx, span := otel.Tracer("trip-service/positions").Start(ctx, "position_request",
		trace.WithLinks(trace.Link{SpanContext: t.link}))
	defer span.End()

	p.m.WorkerActive(ctx, 1)
	defer p.m.WorkerActive(ctx, -1)

	start := time.Now()
	err := p.push.RequestPosition(ctx, t.ID, t.DriverID)
	result := resultOK
	if err != nil {
		result = resultError
		span.RecordError(err)
		span.SetStatus(codes.Error, "push failed")
		p.log.WarnContext(ctx, "position request failed", "trip_id", t.ID.String(), "error", err)
	}
	p.m.PositionRequest(ctx, result, time.Since(start))
}

const (
	resultOK    = "ok"
	resultError = "error"
)
