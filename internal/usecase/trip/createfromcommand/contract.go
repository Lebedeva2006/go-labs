package createfromcommand

import (
	"context"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

type (
	tripCreator interface {
		Execute(ctx context.Context, in model.CreateTripInput) (domain.Trip, error)
	}
	inboxRepository interface {
		Exists(ctx context.Context, commandID uuid.UUID) (bool, error)
		Insert(ctx context.Context, commandID, tripID uuid.UUID) (bool, error)
	}
	txManager interface {
		Do(ctx context.Context, fn func(ctx context.Context) error) error
	}
)
