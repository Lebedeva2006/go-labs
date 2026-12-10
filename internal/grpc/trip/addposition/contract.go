package addposition

import (
	"context"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

type usecase interface {
	Execute(ctx context.Context, in model.AddPositionInput) (domain.Position, error)
}
