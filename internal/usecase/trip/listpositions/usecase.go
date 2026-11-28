package listpositions

import (
	"context"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
)

type Usecase struct{ trips tripRepository }

func New(trips tripRepository) *Usecase { return &Usecase{trips: trips} }

func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) ([]domain.Position, error) {
	if _, err := u.trips.GetByID(ctx, id.String()); err != nil {
		return nil, err
	}
	return u.trips.ListPositions(ctx, id.String())
}
