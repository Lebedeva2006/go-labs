package push

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pushv1 "github.com/Lebedeva2006/go-labs/internal/generated/push/v1"
	"github.com/Lebedeva2006/go-labs/internal/grpc/interceptor"
)

type GRPCClient struct {
	conn    *grpc.ClientConn
	client  pushv1.PushServiceClient
	timeout time.Duration
}


func NewGRPC(addr string, timeout time.Duration, log *slog.Logger) (*GRPCClient, error) {
	unary, err := interceptor.UnaryClient(log)
	if err != nil {
		return nil, fmt.Errorf("push: build client interceptor: %w", err)
	}
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(unary),
	)
	if err != nil {
		return nil, fmt.Errorf("push: create grpc client: %w", err)
	}
	return &GRPCClient{conn: conn, client: pushv1.NewPushServiceClient(conn), timeout: timeout}, nil
}

func (c *GRPCClient) RequestPosition(ctx context.Context, tripID, driverID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	_, err := c.client.SendPush(ctx, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": tripID.String()},
	})
	if err != nil {
		return &RPCError{Code: status.Code(err), Err: err}
	}
	return nil
}

func (c *GRPCClient) Close() error { return c.conn.Close() }