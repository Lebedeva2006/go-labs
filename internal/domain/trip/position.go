package trip

import (
	"time"

	"github.com/google/uuid"
)

const maxFutureSkew = time.Minute

type Position struct {
	ID         int64
	TripID     uuid.UUID
	Coords     Coordinates
	RecordedAt time.Time
}
type StaleTrip struct {
	ID       uuid.UUID
	DriverID uuid.UUID
}

func (p Position) Validate(now time.Time) error {
	if err := p.Coords.Validate(); err != nil {
		return err
	}
	if p.RecordedAt.After(now.Add(maxFutureSkew)) {
		return &ValidationError{Field: "recorded_at", Reason: "must not be in the future"}
	}
	return nil
}

func (t Trip) AcceptsPositions() error {
	if t.Status != TripStatusActive {
		return ErrTripCompleted
	}
	return nil
}
