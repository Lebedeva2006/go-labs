package positions_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/Lebedeva2006/go-labs/internal/worker/positions"
)

const (
	testTimeout = 5 * time.Second
	poolTimeout = time.Second
)

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type stubPusher struct {
	mu      sync.Mutex
	calls   []uuid.UUID
	fn      func(call int) error
	counter atomic.Int32
}

func (s *stubPusher) RequestPosition(_ context.Context, tripID, _ uuid.UUID) error {
	n := int(s.counter.Add(1))
	s.mu.Lock()
	s.calls = append(s.calls, tripID)
	s.mu.Unlock()
	if s.fn != nil {
		return s.fn(n)
	}
	return nil
}

func (s *stubPusher) called() []uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]uuid.UUID(nil), s.calls...)
}

func drain(t *testing.T, q *positions.Queue, p *positions.Pool) {
	t.Helper()
	q.Close()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	if err := p.Wait(ctx); err != nil {
		t.Fatalf("pool did not stop: %v", err)
	}
}

func TestPool_CancelledTripIsSkipped(t *testing.T) {
	q := positions.NewQueue(10)
	push := &stubPusher{}
	kept, cancelled := trip(), trip()
	q.Enqueue(kept, trace.SpanContext{})
	q.Enqueue(cancelled, trace.SpanContext{})
	q.Cancel(cancelled.ID)

	p := positions.NewPool(q, push, 2, poolTimeout, discard(), noopMetrics{})
	p.Start()
	drain(t, q, p)

	got := push.called()
	if len(got) != 1 || got[0] != kept.ID {
		t.Fatalf("calls = %v, want only %v", got, kept.ID)
	}
}

func TestPool_LimitsConcurrency(t *testing.T) {
	const (
		workers = 3
		tasks   = 9
	)
	q := positions.NewQueue(tasks)
	release := make(chan struct{})
	var running, maxRunning, done atomic.Int32

	push := &stubPusher{fn: func(int) error {
		cur := running.Add(1)
		for {
			prev := maxRunning.Load()
			if cur <= prev || maxRunning.CompareAndSwap(prev, cur) {
				break
			}
		}
		<-release
		running.Add(-1)
		done.Add(1)
		return nil
	}}

	for i := 0; i < tasks; i++ {
		q.Enqueue(trip(), trace.SpanContext{})
	}
	p := positions.NewPool(q, push, workers, poolTimeout, discard(), noopMetrics{})
	p.Start()

	deadline := time.After(testTimeout)
	for running.Load() < workers {
		select {
		case <-deadline:
			t.Fatal("workers did not start")
		default:
		}
	}
	close(release)
	drain(t, q, p)

	if got := maxRunning.Load(); got > workers {
		t.Fatalf("max concurrent = %d, want <= %d", got, workers)
	}
	if got := done.Load(); got != tasks {
		t.Fatalf("processed = %d, want %d", got, tasks)
	}
}

func TestPool_PushErrorDoesNotStopWorker(t *testing.T) {
	q := positions.NewQueue(10)
	push := &stubPusher{fn: func(call int) error {
		if call == 1 {
			return errors.New("push down")
		}
		return nil
	}}
	q.Enqueue(trip(), trace.SpanContext{})
	q.Enqueue(trip(), trace.SpanContext{})

	p := positions.NewPool(q, push, 1, poolTimeout, discard(), noopMetrics{})
	p.Start()
	drain(t, q, p)

	if n := len(push.called()); n != 2 {
		t.Fatalf("calls = %d, want 2", n)
	}
}

func TestPool_StopsAfterClose(t *testing.T) {
	q := positions.NewQueue(1)
	p := positions.NewPool(q, &stubPusher{}, 4, poolTimeout, discard(), noopMetrics{})
	p.Start()
	drain(t, q, p)
}

type noopMetrics struct{}

func (noopMetrics) StaleCheck(context.Context, string)                     {}
func (noopMetrics) PositionRequest(context.Context, string, time.Duration) {}
func (noopMetrics) WorkerActive(context.Context, int64)                    {}
