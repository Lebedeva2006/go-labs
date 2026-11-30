package positions

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
)

type Ticker interface {
	C() <-chan time.Time
	Stop()
}

type realTicker struct{ t *time.Ticker }

func NewTicker(d time.Duration) Ticker   { return realTicker{t: time.NewTicker(d)} }
func (r realTicker) C() <-chan time.Time { return r.t.C }
func (r realTicker) Stop()               { r.t.Stop() }

type staleLister interface {
	ListStale(ctx context.Context, staleAfter time.Duration) ([]domain.StaleTrip, error)
}

type Scanner struct {
	repo       staleLister
	queue      *Queue
	ticker     Ticker
	staleAfter time.Duration
	log        *slog.Logger
	wg         sync.WaitGroup
	m          metrics
	cancel     context.CancelFunc
}

func NewScanner(repo staleLister, q *Queue, t Ticker, staleAfter time.Duration, log *slog.Logger, m metrics) *Scanner {
	return &Scanner{repo: repo, queue: q, ticker: t, staleAfter: staleAfter, log: log, m: m}
}

func (s *Scanner) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)
	s.wg.Add(1)
	go s.run(ctx)
}

func (s *Scanner) Wait() { s.wg.Wait() }

func (s *Scanner) Stop() {
	s.cancel()
	s.wg.Wait()
}

func (s *Scanner) run(ctx context.Context) {
	defer s.wg.Done()
	defer s.ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.ticker.C():
			s.scan(ctx)
		}
	}
}

func (s *Scanner) scan(ctx context.Context) {
	ctx, span := otel.Tracer("trip-service/positions").Start(ctx, "stale_check")
	defer span.End()

	trips, err := s.repo.ListStale(ctx, s.staleAfter)
	if err != nil {
		span.RecordError(err)
		s.log.ErrorContext(ctx, "list stale trips failed", "error", err)
		return
	}
	link := span.SpanContext()
	for _, t := range trips {
		res := s.queue.Enqueue(t, link)
		if res == ResultDropped {
			s.log.WarnContext(ctx, "position queue is full, trip dropped", "trip_id", t.ID.String())
		}
		s.m.StaleCheck(ctx, string(res))
	}
}
