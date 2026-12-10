package create

import (
	"context"
	"log/slog"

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

func (h *Handler) Handle(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	in, err := toInput(req)
	if err != nil {
		return nil, domainerror.Wrap(ctx, h.log, err)
	}
	t, err := h.uc.Execute(ctx, in)
	if err != nil {
		return nil, domainerror.Wrap(ctx, h.log, err)
	}
	return convert.ToProtoTrip(t), nil
}

func toInput(req *tripv1.CreateTripRequest) (model.CreateTripInput, error) {
	userID, err := convert.ParseID("user_id", req.GetUserId())
	if err != nil {
		return model.CreateTripInput{}, err
	}
	driverID, err := convert.ParseID("driver_id", req.GetDriverId())
	if err != nil {
		return model.CreateTripInput{}, err
	}
	start, ok := convert.ToDomainCoordinates(req.GetStartPoint())
	if !ok {
		return model.CreateTripInput{}, convert.Required("start_point")
	}
	end, ok := convert.ToDomainCoordinates(req.GetEndPoint())
	if !ok {
		return model.CreateTripInput{}, convert.Required("end_point")
	}
	return model.CreateTripInput{
		UserID: userID, DriverID: driverID,
		StartPoint: start, EndPoint: end,
		Price: req.GetPrice(),
	}, nil
}
