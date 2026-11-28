//go:generate mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package positions

import (
	"context"

	"github.com/google/uuid"
)

type pusher interface {
	RequestPosition(ctx context.Context, tripID, driverID uuid.UUID) error
}
