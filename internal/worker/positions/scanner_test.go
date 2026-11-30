package positions_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/worker/positions"
)

const (
	scanStaleAfter = time.Minute
	smallQueue     = 2
	manyTrips      = 5
)

type fakeTicker struct{ ch chan time.Time }

func newFakeTicker() *fakeTicker { return &fakeTicker{ch: make(chan time.Time)} }

func (f *fakeTicker) C() <-chan time.Time { return f.ch }
func (f *fakeTicker) Stop()               {}

type fakeRepo struct {
	trips []domain.StaleTrip
	calls chan struct{}
}

func newFakeRepo(trips ...domain.StaleTrip) *fakeRepo {
	return &fakeRepo{trips: trips, calls: make(chan struct{}, 16)}
}

func (f *fakeRepo) ListStale(context.Context, time.Duration) ([]domain.StaleTrip, error) {
	f.calls <- struct{}{}
	return f.trips, nil
}

func makeTrips(n int) []domain.StaleTrip {
	out := make([]domain.StaleTrip, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, domain.StaleTrip{ID: uuid.New(), DriverID: uuid.New()})
	}
	return out
}

func tick(t *testing.T, tk *fakeTicker) {
	t.Helper()
	timeout := time.After(testTimeout)
	select {
	case tk.ch <- time.Now():
	case <-timeout:
		t.Fatal("scanner did not accept tick")
	}
	select {
	case tk.ch <- time.Now():
	case <-timeout:
		t.Fatal("scanner did not finish the scan")
	}
}

func startScanner(t *testing.T, repo *fakeRepo, q *positions.Queue, tk *fakeTicker) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := positions.NewScanner(repo, q, tk, scanStaleAfter, discard(), noopMetrics{})
	s.Start(ctx)
	return func() {
		cancel()
		s.Wait()
	}
}

func TestScanner_TickQueuesTrips(t *testing.T) {
	trips := makeTrips(3)
	repo := newFakeRepo(trips...)
	q := positions.NewQueue(10)
	tk := newFakeTicker()
	stop := startScanner(t, repo, q, tk)
	defer stop()

	tick(t, tk)

	if q.Len() != len(trips) {
		t.Fatalf("queue len = %d, want %d", q.Len(), len(trips))
	}
}

func TestScanner_DuplicateNotQueuedAgain(t *testing.T) {
	trips := makeTrips(2)
	repo := newFakeRepo(trips...)
	q := positions.NewQueue(10)
	tk := newFakeTicker()
	stop := startScanner(t, repo, q, tk)
	defer stop()

	tick(t, tk)
	tick(t, tk)

	if q.Len() != len(trips) {
		t.Fatalf("queue len = %d, want %d (duplicates must be skipped)", q.Len(), len(trips))
	}
}

func TestScanner_FullQueueDoesNotBlock(t *testing.T) {
	repo := newFakeRepo(makeTrips(manyTrips)...)
	q := positions.NewQueue(smallQueue)
	tk := newFakeTicker()
	stop := startScanner(t, repo, q, tk)
	defer stop()

	tick(t, tk)

	if q.Len() != smallQueue {
		t.Fatalf("queue len = %d, want %d", q.Len(), smallQueue)
	}
}

func TestScanner_StopsOnCancel(t *testing.T) {
	repo := newFakeRepo()
	q := positions.NewQueue(1)
	tk := newFakeTicker()
	ctx, cancel := context.WithCancel(context.Background())
	s := positions.NewScanner(repo, q, tk, scanStaleAfter, discard(), noopMetrics{})
	s.Start(ctx)

	cancel()

	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("scanner did not stop after cancel")
	}
}

func TestScanner_RepoErrorKeepsRunning(t *testing.T) {
	repo := &errRepo{calls: make(chan struct{}, 16)}
	q := positions.NewQueue(1)
	tk := newFakeTicker()
	ctx, cancel := context.WithCancel(context.Background())
	s := positions.NewScanner(repo, q, tk, scanStaleAfter, discard(), noopMetrics{})
	s.Start(ctx)

	tick(t, tk)
	cancel()
	s.Wait()

	if len(repo.calls) < 1 {
		t.Fatal("ListStale was not called")
	}
}

type errRepo struct{ calls chan struct{} }

func (e *errRepo) ListStale(context.Context, time.Duration) ([]domain.StaleTrip, error) {
	e.calls <- struct{}{}
	return nil, context.DeadlineExceeded
}
