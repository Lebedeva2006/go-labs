package finish_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/usecase/trip/finish"
)

type pubTrips struct {
	trip domain.Trip
}

func (f *pubTrips) GetByID(context.Context, string) (domain.Trip, error) { return f.trip, nil }
func (f *pubTrips) Finish(context.Context, string, time.Time) error      { return nil }

type pubHistory struct{}

func (pubHistory) Create(context.Context, string, *domain.TripStatus, domain.TripStatus, string) error {
	return nil
}

type pubTx struct{}

func (pubTx) Do(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type pubMetrics struct{}

func (pubMetrics) TripCompleted(context.Context) {}

type recordingPublisher struct {
	calls []domain.Trip
	err   error
}

func (r *recordingPublisher) PublishTripCompleted(_ context.Context, t domain.Trip) error {
	r.calls = append(r.calls, t)
	return r.err
}

func newUsecase(trips *pubTrips, p *recordingPublisher) *finish.Usecase {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return finish.New(trips, pubHistory{}, pubTx{}, pubMetrics{}, log, finish.WithPublisher(p))
}

func TestExecute_PublishesCompletedEvent(t *testing.T) {
	id := uuid.New()
	trips := &pubTrips{trip: domain.Trip{ID: id, UserID: uuid.New(), DriverID: uuid.New(), Price: 100, Status: domain.TripStatusActive}}
	pub := &recordingPublisher{}

	if _, err := newUsecase(trips, pub).Execute(context.Background(), id); err != nil {
		t.Fatal(err)
	}

	if len(pub.calls) != 1 {
		t.Fatalf("published %d events, want 1", len(pub.calls))
	}
	got := pub.calls[0]
	if got.ID != id || got.Status != domain.TripStatusCompleted || got.FinishedAt == nil {
		t.Fatalf("event must carry the completed trip, got %+v", got)
	}
}

func TestExecute_PublishErrorDoesNotFailFinish(t *testing.T) {
	id := uuid.New()
	trips := &pubTrips{trip: domain.Trip{ID: id, Status: domain.TripStatusActive}}
	pub := &recordingPublisher{err: errors.New("broker is down")}

	if _, err := newUsecase(trips, pub).Execute(context.Background(), id); err != nil {
		t.Fatalf("finish must succeed even if publish fails, got %v", err)
	}
	if len(pub.calls) != 1 {
		t.Fatalf("publish must be attempted once, got %d", len(pub.calls))
	}
}

type failingTrips struct{ pubTrips }

func (failingTrips) Finish(context.Context, string, time.Time) error { return domain.ErrTripCompleted }

func TestExecute_NoEventWhenFinishFails(t *testing.T) {
	id := uuid.New()
	trips := &failingTrips{pubTrips{trip: domain.Trip{ID: id, Status: domain.TripStatusActive}}}
	pub := &recordingPublisher{}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	uc := finish.New(trips, pubHistory{}, pubTx{}, pubMetrics{}, log, finish.WithPublisher(pub))
	if _, err := uc.Execute(context.Background(), id); !errors.Is(err, domain.ErrTripCompleted) {
		t.Fatalf("want ErrTripCompleted, got %v", err)
	}
	if len(pub.calls) != 0 {
		t.Fatal("no event must be published when finishing failed")
	}
}
