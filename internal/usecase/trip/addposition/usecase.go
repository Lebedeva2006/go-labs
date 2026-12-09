package addposition

import (
	"context"
	"time"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

type Usecase struct {
	trips  tripRepository
	tx     txManager
	m      metrics
	cancel canceller
	now    func() time.Time
}

func New(trips tripRepository, tx txManager, m metrics, cancel canceller) *Usecase {
	return &Usecase{
		trips:  trips,
		tx:     tx,
		m:      m,
		cancel: cancel,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

func (u *Usecase) Execute(ctx context.Context, in model.AddPositionInput) (domain.Position, error) {
	p := domain.Position{
		TripID:     in.TripID,
		Coords:     in.Coords,
		RecordedAt: in.RecordedAt,
	}
	if err := p.Validate(u.now()); err != nil {
		return domain.Position{}, err
	}

	var saved domain.Position
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		trip, err := u.trips.GetByID(ctx, in.TripID.String())
		if err != nil {
			return err
		}
		if err := trip.AcceptsPositions(); err != nil {
			return err
		}
		saved, err = u.trips.AddPosition(ctx, p)
		if err != nil {
			return err
		}
		return u.trips.TouchLastPosition(ctx, in.TripID.String(), p.RecordedAt)
	})
	if err != nil {
		return domain.Position{}, err
	}

	u.m.PositionSaved(ctx)
	u.cancel.Cancel(in.TripID)
	return saved, nil
}
