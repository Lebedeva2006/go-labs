package finish

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
)

type Usecase struct {
	trips   tripRepository
	history historyRepository
	tx      txManager
	m       metrics
	log     *slog.Logger
}

func New(trips tripRepository, history historyRepository, tx txManager, m metrics, log *slog.Logger) *Usecase {
	return &Usecase{trips: trips, history: history, tx: tx, m: m, log: log}
}

func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) (domain.Trip, error) {
	now := time.Now().UTC()
	sid := id.String()
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		trip, err := u.trips.GetByID(ctx, sid)
		if err != nil {
			return err
		}
		if err := trip.Finish(now); err != nil {
			return err
		}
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
	return u.trips.GetByID(ctx, sid)
}
