package addposition

import (
	"context"
	"log/slog"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	tripv1 "github.com/Lebedeva2006/go-labs/internal/generated/trip/v1"
	"github.com/Lebedeva2006/go-labs/internal/grpc/convert"
	"github.com/Lebedeva2006/go-labs/internal/grpc/domainerror"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

type Handler struct {
	uc  usecase
	log *slog.Logger
}

func New(uc usecase, log *slog.Logger) *Handler { return &Handler{uc: uc, log: log} }

func (h *Handler) Handle(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	in, err := toInput(req)
	if err != nil {
		return nil, domainerror.Wrap(ctx, h.log, err)
	}
	p, err := h.uc.Execute(ctx, in)
	if err != nil {
		return nil, domainerror.Wrap(ctx, h.log, err)
	}
	return convert.ToProtoPosition(p), nil
}

func toInput(req *tripv1.AddPositionRequest) (model.AddPositionInput, error) {
	id, err := convert.ParseID("trip_id", req.GetTripId())
	if err != nil {
		return model.AddPositionInput{}, err
	}
	coords, ok := convert.ToDomainCoordinates(req.GetCoordinates())
	if !ok {
		return model.AddPositionInput{}, convert.Required("coordinates")
	}
	ts := req.GetRecordedAt()
	if ts == nil {
		return model.AddPositionInput{}, convert.Required("recorded_at")
	}
	if err := ts.CheckValid(); err != nil {
		return model.AddPositionInput{}, &domain.ValidationError{Field: "recorded_at", Reason: "is not a valid timestamp"}
	}
	return model.AddPositionInput{TripID: id, Coords: coords, RecordedAt: ts.AsTime()}, nil
}
