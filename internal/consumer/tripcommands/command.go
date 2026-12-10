package tripcommands

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

var errInvalidJSON = errors.New("invalid json")

type createTripCommand struct {
	CommandID  *uuid.UUID `json:"command_id"`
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

func parse(value []byte) (uuid.UUID, model.CreateTripInput, error) {
	var c createTripCommand
	if err := json.Unmarshal(value, &c); err != nil {
		return uuid.Nil, model.CreateTripInput{}, fmt.Errorf("%w: %w", errInvalidJSON, err)
	}

	switch {
	case c.CommandID == nil || *c.CommandID == uuid.Nil:
		return uuid.Nil, model.CreateTripInput{}, required("command_id")
	case c.UserID == nil:
		return uuid.Nil, model.CreateTripInput{}, required("user_id")
	case c.DriverID == nil:
		return uuid.Nil, model.CreateTripInput{}, required("driver_id")
	case c.Price == nil:
		return uuid.Nil, model.CreateTripInput{}, required("price")
	case !c.StartPoint.ok():
		return uuid.Nil, model.CreateTripInput{}, required("start_point")
	case !c.EndPoint.ok():
		return uuid.Nil, model.CreateTripInput{}, required("end_point")
	}

	return *c.CommandID, model.CreateTripInput{
		UserID: *c.UserID, DriverID: *c.DriverID, Price: *c.Price,
		StartPoint: domain.Coordinates{Latitude: *c.StartPoint.Latitude, Longitude: *c.StartPoint.Longitude},
		EndPoint:   domain.Coordinates{Latitude: *c.EndPoint.Latitude, Longitude: *c.EndPoint.Longitude},
	}, nil
}

func required(field string) error {
	return &domain.ValidationError{Field: field, Reason: "is required"}
}
