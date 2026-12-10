package domainerror

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
)

func Status(err error) error {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrTripNotFound):
		return status.Error(codes.NotFound, "trip not found")
	case errors.Is(err, domain.ErrTripCompleted):
		return status.Error(codes.FailedPrecondition, "trip is already completed")
	case errors.Is(err, domain.ErrDriverBusy):
		return status.Error(codes.AlreadyExists, "driver already has an active trip")
	default:
		return status.Error(codes.Internal, "internal error")
	}
}

func Wrap(ctx context.Context, log *slog.Logger, err error) error {
	st := Status(err)
	if status.Code(st) == codes.Internal {
		log.ErrorContext(ctx, "internal error", "error", err)
	}
	return st
}
