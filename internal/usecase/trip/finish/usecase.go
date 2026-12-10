package finish

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
)

type Usecase struct {
	trips     tripRepository
	history   historyRepository
	tx        txManager
	m         metrics
	log       *slog.Logger
	publisher eventPublisher
}

type Option func(*Usecase)

func WithPublisher(p eventPublisher) Option {
	return func(u *Usecase) { u.publisher = p }
}

type noopPublisher struct{}

func (noopPublisher) PublishTripCompleted(context.Context, domain.Trip) error { return nil }

func New(trips tripRepository, history historyRepository, tx txManager, m metrics, log *slog.Logger, opts ...Option) *Usecase {
	u := &Usecase{trips: trips, history: history, tx: tx, m: m, log: log, publisher: noopPublisher{}}
	for _, opt := range opts {
		opt(u)
	}
	return u
}

func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) (domain.Trip, error) {
	now := time.Now().UTC()
	sid := id.String()
	var completed domain.Trip
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		trip, err := u.trips.GetByID(ctx, sid)
		if err != nil {
			return err
		}
		if err := trip.Finish(now); err != nil {
			return err
		}
		completed = trip
		if err := u.trips.Finish(ctx, sid, now); err != nil {
			return err
		}
		active := domain.TripStatusActive
		return u.history.Create(ctx, sid, &active, domain.TripStatusCompleted, "trip finished")
	})
	if err != nil {
		return domain.Trip{}, err
	}
	u.m.TripCompleted(ctx)
	u.log.InfoContext(ctx, "trip completed", "trip_id", sid)
	if err := u.publisher.PublishTripCompleted(ctx, completed); err != nil {
		u.log.ErrorContext(ctx, "failed to publish trip.completed event", "trip_id", sid, "error", err)
	}
	return u.trips.GetByID(ctx, sid)
}
