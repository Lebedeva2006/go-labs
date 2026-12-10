package convert

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	tripv1 "github.com/Lebedeva2006/go-labs/internal/generated/trip/v1"
)

func ParseID(field, raw string) (uuid.UUID, error) {
	if raw == "" {
		return uuid.Nil, &domain.ValidationError{Field: field, Reason: "is required"}
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, &domain.ValidationError{Field: field, Reason: "must be a valid UUID"}
	}
	return id, nil
}

func Required(field string) error {
	return &domain.ValidationError{Field: field, Reason: "is required"}
}

func ToProtoStatus(s domain.TripStatus) tripv1.TripStatus {
	switch s {
	case domain.TripStatusActive:
		return tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case domain.TripStatusCompleted:
		return tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	}
}

func ToDomainStatus(s tripv1.TripStatus) (domain.TripStatus, error) {
	switch s {
	case tripv1.TripStatus_TRIP_STATUS_ACTIVE:
		return domain.TripStatusActive, nil
	case tripv1.TripStatus_TRIP_STATUS_COMPLETED:
		return domain.TripStatusCompleted, nil
	case tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED:
		return "", errors.New("status is unspecified")
	default:
		return "", fmt.Errorf("unknown status %d", s)
	}
}

func ToProtoCoordinates(c domain.Coordinates) *tripv1.Coordinates {
	return &tripv1.Coordinates{Latitude: c.Latitude, Longitude: c.Longitude}
}

// which is required for validating required fields in gRPC handlers.
//
//nolint:unparam // bool distinguishes "coordinates not provided" from "zero coordinates",
func ToDomainCoordinates(c *tripv1.Coordinates) (domain.Coordinates, bool) {
	if c == nil {
		return domain.Coordinates{}, false
	}
	return domain.Coordinates{Latitude: c.GetLatitude(), Longitude: c.GetLongitude()}, true
}

func toTimestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func toTimestampPtr(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return toTimestamp(*t)
}

func fromTimestamp(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}

func fromTimestampPtr(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	t := ts.AsTime()
	return &t
}

func ToProtoTrip(t domain.Trip) *tripv1.Trip {
	return &tripv1.Trip{
		Id:             t.ID.String(),
		UserId:         t.UserID.String(),
		DriverId:       t.DriverID.String(),
		StartPoint:     ToProtoCoordinates(t.StartPoint),
		EndPoint:       ToProtoCoordinates(t.EndPoint),
		Price:          t.Price,
		Status:         ToProtoStatus(t.Status),
		StartedAt:      toTimestamp(t.StartedAt),
		FinishedAt:     toTimestampPtr(t.FinishedAt),
		LastPositionAt: toTimestampPtr(t.LastPositionAt),
	}
}

func ToDomainTrip(p *tripv1.Trip) (domain.Trip, error) {
	if p == nil {
		return domain.Trip{}, errors.New("trip is nil")
	}
	id, err := ParseID("id", p.GetId())
	if err != nil {
		return domain.Trip{}, err
	}
	userID, err := ParseID("user_id", p.GetUserId())
	if err != nil {
		return domain.Trip{}, err
	}
	driverID, err := ParseID("driver_id", p.GetDriverId())
	if err != nil {
		return domain.Trip{}, err
	}
	start, _ := ToDomainCoordinates(p.GetStartPoint())
	end, _ := ToDomainCoordinates(p.GetEndPoint())
	st, err := ToDomainStatus(p.GetStatus())
	if err != nil {
		return domain.Trip{}, err
	}
	return domain.Trip{
		ID: id, UserID: userID, DriverID: driverID,
		StartPoint: start, EndPoint: end,
		Price:          p.GetPrice(),
		Status:         st,
		StartedAt:      fromTimestamp(p.GetStartedAt()),
		FinishedAt:     fromTimestampPtr(p.GetFinishedAt()),
		LastPositionAt: fromTimestampPtr(p.GetLastPositionAt()),
	}, nil
}

func ToProtoPosition(p domain.Position) *tripv1.Position {
	return &tripv1.Position{
		Id:          p.ID,
		TripId:      p.TripID.String(),
		Coordinates: ToProtoCoordinates(p.Coords),
		RecordedAt:  toTimestamp(p.RecordedAt),
	}
}

func ToDomainPosition(p *tripv1.Position) (domain.Position, error) {
	if p == nil {
		return domain.Position{}, errors.New("position is nil")
	}
	tripID, err := ParseID("trip_id", p.GetTripId())
	if err != nil {
		return domain.Position{}, err
	}
	coords, _ := ToDomainCoordinates(p.GetCoordinates())
	return domain.Position{
		ID: p.GetId(), TripID: tripID, Coords: coords,
		RecordedAt: fromTimestamp(p.GetRecordedAt()),
	}, nil
}

func ToProtoPositions(ps []domain.Position) []*tripv1.Position {
	out := make([]*tripv1.Position, 0, len(ps))
	for _, p := range ps {
		out = append(out, ToProtoPosition(p))
	}
	return out
}
