package server

import (
	"context"
	"errors"
	"log/slog"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	tripv1 "github.com/Lebedeva2006/go-labs/internal/generated/trip/v1"
	"github.com/Lebedeva2006/go-labs/internal/grpc/interceptor"
)

type Server struct {
	srv    *grpc.Server
	health *health.Server
	log    *slog.Logger
}

func New(log *slog.Logger, trips tripv1.TripServiceServer) (*Server, error) {
	metrics, err := interceptor.Metrics()
	if err != nil {
		return nil, err
	}

	srv := grpc.NewServer(grpc.ChainUnaryInterceptor(
		interceptor.Tracing(),
		interceptor.Logging(log),
		metrics,
		interceptor.Recover(log),
	))

	tripv1.RegisterTripServiceServer(srv, trips)

	hs := health.NewServer()
	healthpb.RegisterHealthServer(srv, hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	hs.SetServingStatus(tripv1.TripService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)

	reflection.Register(srv)

	return &Server{srv: srv, health: hs, log: log}, nil
}

func (s *Server) Serve(lis net.Listener) error {
	if err := s.srv.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}

func (s *Server) Shutdown(ctx context.Context) {
	s.health.Shutdown()

	done := make(chan struct{})
	go func() {
		s.srv.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		s.log.Warn("grpc graceful stop timed out, forcing stop")
		s.srv.Stop()
		<-done
	}
}
