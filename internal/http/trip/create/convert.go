package create

import (
	"github.com/google/uuid"

	"github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

type createRequest struct {
	UserID     *uuid.UUID `json:"user_id"`
	DriverID   *uuid.UUID `json:"driver_id"`
	StartPoint *point     `json:"start_point"`
	EndPoint   *point     `json:"end_point"`
	Price      *int64     `json:"price"`
}

type point struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func (p *point) ok() bool { return p != nil && p.Latitude != nil && p.Longitude != nil }

func toInput(r createRequest) (model.CreateTripInput, error) {
	switch {
	case r.UserID == nil:
		return model.CreateTripInput{}, required("user_id")
	case r.DriverID == nil:
		return model.CreateTripInput{}, required("driver_id")
	case r.Price == nil:
		return model.CreateTripInput{}, required("price")
	case !r.StartPoint.ok():
		return model.CreateTripInput{}, required("start_point")
	case !r.EndPoint.ok():
		return model.CreateTripInput{}, required("end_point")
	}
	return model.CreateTripInput{
		UserID: *r.UserID, DriverID: *r.DriverID, Price: *r.Price,
		StartPoint: trip.Coordinates{Latitude: *r.StartPoint.Latitude, Longitude: *r.StartPoint.Longitude},
		EndPoint:   trip.Coordinates{Latitude: *r.EndPoint.Latitude, Longitude: *r.EndPoint.Longitude},
	}, nil
}

func required(field string) error {
	return &trip.ValidationError{Field: field, Reason: "is required"}
}
