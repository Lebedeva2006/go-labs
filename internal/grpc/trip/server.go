package trip

import (
	"context"

	tripv1 "github.com/Lebedeva2006/go-labs/internal/generated/trip/v1"
	addpositionh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/addposition"
	createh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/create"
	finishh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/finish"
	geth "github.com/Lebedeva2006/go-labs/internal/grpc/trip/get"
	listpositionsh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/listpositions"
)

type Server struct {
	tripv1.UnimplementedTripServiceServer

	create        *createh.Handler
	get           *geth.Handler
	finish        *finishh.Handler
	addPosition   *addpositionh.Handler
	listPositions *listpositionsh.Handler
}

func New(
	create *createh.Handler,
	get *geth.Handler,
	finish *finishh.Handler,
	addPosition *addpositionh.Handler,
	listPositions *listpositionsh.Handler,
) *Server {
	return &Server{create: create, get: get, finish: finish, addPosition: addPosition, listPositions: listPositions}
}

func (s *Server) CreateTrip(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	return s.create.Handle(ctx, req)
}

func (s *Server) GetTrip(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	return s.get.Handle(ctx, req)
}

func (s *Server) FinishTrip(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	return s.finish.Handle(ctx, req)
}

func (s *Server) AddPosition(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	return s.addPosition.Handle(ctx, req)
}

func (s *Server) ListPositions(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	return s.listPositions.Handle(ctx, req)
}
