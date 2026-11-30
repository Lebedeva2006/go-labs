//go:generate mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package positions

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type pusher interface {
	RequestPosition(ctx context.Context, tripID, driverID uuid.UUID) error
}

type metrics interface {
	StaleCheck(ctx context.Context, result string)
	PositionRequest(ctx context.Context, result string, d time.Duration)
	WorkerActive(ctx context.Context, delta int64)
}
