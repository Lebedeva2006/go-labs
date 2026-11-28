//go:generate mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package addposition

import (
	"context"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
)

type (
	tripRepository interface {
		GetByID(ctx context.Context, id string) (domain.Trip, error)
		AddPosition(ctx context.Context, p domain.Position) (domain.Position, error)
		TouchLastPosition(ctx context.Context, tripID string, at time.Time) error
	}
	txManager interface {
		Do(ctx context.Context, fn func(ctx context.Context) error) error
	}
	metrics interface {
		PositionSaved(ctx context.Context)
	}
	canceller interface {
		Cancel(tripID uuid.UUID)
	}
)
