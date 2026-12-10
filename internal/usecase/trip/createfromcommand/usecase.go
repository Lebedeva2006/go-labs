package createfromcommand

import (
	"context"
	"errors"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

var errDuplicate = errors.New("duplicate command")

type Result struct {
	Trip      domain.Trip
	Duplicate bool 
}

type Usecase struct {
	create tripCreator
	inbox  inboxRepository
	tx     txManager
}

func New(create tripCreator, inbox inboxRepository, tx txManager) *Usecase {
	return &Usecase{create: create, inbox: inbox, tx: tx}
}

func (u *Usecase) Execute(ctx context.Context, commandID uuid.UUID, in model.CreateTripInput) (Result, error) {
	var res Result
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		seen, err := u.inbox.Exists(ctx, commandID)
		if err != nil {
			return err
		}
		if seen {
			return errDuplicate
		}

		trip, err := u.create.Execute(ctx, in)
		if err != nil {
			return err
		}

		inserted, err := u.inbox.Insert(ctx, commandID, trip.ID)
		if err != nil {
			return err
		}
		if !inserted {
			return errDuplicate
		}

		res.Trip = trip
		return nil
	})
	switch {
	case errors.Is(err, errDuplicate):
		return Result{Duplicate: true}, nil
	case err != nil:
		return Result{}, err
	default:
		return res, nil
	}
}