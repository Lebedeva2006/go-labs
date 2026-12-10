package listpositions

import (
	"context"
	"log/slog"

	tripv1 "github.com/Lebedeva2006/go-labs/internal/generated/trip/v1"
	"github.com/Lebedeva2006/go-labs/internal/grpc/convert"
	"github.com/Lebedeva2006/go-labs/internal/grpc/domainerror"
)

type Handler struct {
	uc  usecase
	log *slog.Logger
}

func New(uc usecase, log *slog.Logger) *Handler { return &Handler{uc: uc, log: log} }

func (h *Handler) Handle(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	id, err := convert.ParseID("trip_id", req.GetTripId())
	if err != nil {
		return nil, domainerror.Wrap(ctx, h.log, err)
	}
	ps, err := h.uc.Execute(ctx, id)
	if err != nil {
		return nil, domainerror.Wrap(ctx, h.log, err)
	}
	return &tripv1.ListPositionsResponse{Positions: convert.ToProtoPositions(ps)}, nil
}
