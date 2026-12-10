package trip_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	tripv1 "github.com/Lebedeva2006/go-labs/internal/generated/trip/v1"
	grpctrip "github.com/Lebedeva2006/go-labs/internal/grpc/trip"
	addpositionh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/addposition"
	createh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/create"
	finishh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/finish"
	geth "github.com/Lebedeva2006/go-labs/internal/grpc/trip/get"
	listpositionsh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/listpositions"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

type fakeCreate struct {
	trip domain.Trip
	err  error
}

func (f fakeCreate) Execute(context.Context, model.CreateTripInput) (domain.Trip, error) {
	return f.trip, f.err
}

type fakeByID struct {
	trip domain.Trip
	err  error
}

func (f fakeByID) Execute(context.Context, uuid.UUID) (domain.Trip, error) { return f.trip, f.err }

type fakeAdd struct {
	pos domain.Position
	err error
}

func (f fakeAdd) Execute(context.Context, model.AddPositionInput) (domain.Position, error) {
	return f.pos, f.err
}

type fakeList struct {
	ps  []domain.Position
	err error
}

func (f fakeList) Execute(context.Context, uuid.UUID) ([]domain.Position, error) { return f.ps, f.err }


type stubs struct {
	trip domain.Trip
	pos  domain.Position
	err  error
}

func newServer(s stubs) *grpctrip.Server {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return grpctrip.New(
		createh.New(fakeCreate{s.trip, s.err}, log),
		geth.New(fakeByID{s.trip, s.err}, log),
		finishh.New(fakeByID{s.trip, s.err}, log),
		addpositionh.New(fakeAdd{s.pos, s.err}, log),
		listpositionsh.New(fakeList{[]domain.Position{s.pos}, s.err}, log),
	)
}

var errCases = []struct {
	name string
	err  error
	want codes.Code
}{
	{"validation", &domain.ValidationError{Field: "price", Reason: "must not be negative"}, codes.InvalidArgument},
	{"wrapped validation", fmt.Errorf("start_point: %w", &domain.ValidationError{Field: "latitude", Reason: "bad"}), codes.InvalidArgument},
	{"not found", domain.ErrTripNotFound, codes.NotFound},
	{"completed", domain.ErrTripCompleted, codes.FailedPrecondition},
	{"driver busy", domain.ErrDriverBusy, codes.AlreadyExists},
	{"wrapped driver busy", fmt.Errorf("x: %w", domain.ErrDriverBusy), codes.AlreadyExists},
	{"other", errors.New("boom"), codes.Internal},
}

func sampleTrip() domain.Trip {
	fin := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	return domain.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		StartPoint: domain.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   domain.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      1450, Status: domain.TripStatusCompleted,
		StartedAt:  time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC),
		FinishedAt: &fin,
	}
}

func samplePosition(tripID uuid.UUID) domain.Position {
	return domain.Position{
		ID: 7, TripID: tripID,
		Coords:     domain.Coordinates{Latitude: 59.9, Longitude: 30.3},
		RecordedAt: time.Date(2026, 8, 24, 12, 5, 0, 0, time.UTC),
	}
}

func validCreateRequest() *tripv1.CreateTripRequest {
	return &tripv1.CreateTripRequest{
		UserId: uuid.NewString(), DriverId: uuid.NewString(),
		StartPoint: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   &tripv1.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      100,
	}
}

func validAddRequest(tripID uuid.UUID) *tripv1.AddPositionRequest {
	return &tripv1.AddPositionRequest{
		TripId:      tripID.String(),
		Coordinates: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3},
		RecordedAt:  timestamppb.New(time.Now().Add(-time.Minute)),
	}
}

func requireCode(t *testing.T, err error, want codes.Code) {
	t.Helper()
	if got := status.Code(err); got != want {
		t.Fatalf("code = %v, want %v (err: %v)", got, want, err)
	}
}


func TestCreateTrip(t *testing.T) {
	tr := sampleTrip()
	got, err := newServer(stubs{trip: tr}).CreateTrip(context.Background(), validCreateRequest())
	if err != nil {
		t.Fatal(err)
	}
	if got.GetId() != tr.ID.String() || got.GetPrice() != 1450 || got.GetStatus() != tripv1.TripStatus_TRIP_STATUS_COMPLETED {
		t.Fatalf("unexpected trip: %v", got)
	}
}

func TestCreateTrip_Errors(t *testing.T) {
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newServer(stubs{err: tc.err}).CreateTrip(context.Background(), validCreateRequest())
			requireCode(t, err, tc.want)
		})
	}
}

func TestCreateTrip_BadRequest(t *testing.T) {
	bad := map[string]*tripv1.CreateTripRequest{
		"empty":         {},
		"bad user uuid": {UserId: "nope", DriverId: uuid.NewString()},
		"no start":      {UserId: uuid.NewString(), DriverId: uuid.NewString(), EndPoint: &tripv1.Coordinates{}},
		"no end":        {UserId: uuid.NewString(), DriverId: uuid.NewString(), StartPoint: &tripv1.Coordinates{}},
	}
	for name, req := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := newServer(stubs{}).CreateTrip(context.Background(), req)
			requireCode(t, err, codes.InvalidArgument)
		})
	}
}


func TestGetTrip(t *testing.T) {
	tr := sampleTrip()
	got, err := newServer(stubs{trip: tr}).GetTrip(context.Background(), &tripv1.GetTripRequest{TripId: tr.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetId() != tr.ID.String() || got.GetFinishedAt() == nil {
		t.Fatalf("unexpected trip: %v", got)
	}
}

func TestGetTrip_Errors(t *testing.T) {
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newServer(stubs{err: tc.err}).GetTrip(context.Background(), &tripv1.GetTripRequest{TripId: uuid.NewString()})
			requireCode(t, err, tc.want)
		})
	}
	t.Run("bad uuid", func(t *testing.T) {
		_, err := newServer(stubs{}).GetTrip(context.Background(), &tripv1.GetTripRequest{TripId: "x"})
		requireCode(t, err, codes.InvalidArgument)
	})
}


func TestFinishTrip(t *testing.T) {
	tr := sampleTrip()
	got, err := newServer(stubs{trip: tr}).FinishTrip(context.Background(), &tripv1.FinishTripRequest{TripId: tr.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetStatus() != tripv1.TripStatus_TRIP_STATUS_COMPLETED {
		t.Fatalf("unexpected status: %v", got.GetStatus())
	}
}

func TestFinishTrip_Errors(t *testing.T) {
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newServer(stubs{err: tc.err}).FinishTrip(context.Background(), &tripv1.FinishTripRequest{TripId: uuid.NewString()})
			requireCode(t, err, tc.want)
		})
	}
	t.Run("empty id", func(t *testing.T) {
		_, err := newServer(stubs{}).FinishTrip(context.Background(), &tripv1.FinishTripRequest{})
		requireCode(t, err, codes.InvalidArgument)
	})
}


func TestAddPosition(t *testing.T) {
	id := uuid.New()
	pos := samplePosition(id)
	got, err := newServer(stubs{pos: pos}).AddPosition(context.Background(), validAddRequest(id))
	if err != nil {
		t.Fatal(err)
	}
	if got.GetId() != 7 || got.GetTripId() != id.String() || got.GetCoordinates().GetLatitude() != 59.9 {
		t.Fatalf("unexpected position: %v", got)
	}
}

func TestAddPosition_Errors(t *testing.T) {
	id := uuid.New()
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newServer(stubs{err: tc.err}).AddPosition(context.Background(), validAddRequest(id))
			requireCode(t, err, tc.want)
		})
	}
}

func TestAddPosition_BadRequest(t *testing.T) {
	id := uuid.New()
	noCoords := validAddRequest(id)
	noCoords.Coordinates = nil
	noTime := validAddRequest(id)
	noTime.RecordedAt = nil
	badTime := validAddRequest(id)
	badTime.RecordedAt = &timestamppb.Timestamp{Seconds: 1 << 60}

	for name, req := range map[string]*tripv1.AddPositionRequest{
		"no coordinates": noCoords, "no recorded_at": noTime, "invalid recorded_at": badTime,
		"bad trip id": {TripId: "x"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := newServer(stubs{}).AddPosition(context.Background(), req)
			requireCode(t, err, codes.InvalidArgument)
		})
	}
}


func TestListPositions(t *testing.T) {
	id := uuid.New()
	got, err := newServer(stubs{pos: samplePosition(id)}).ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: id.String()})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.GetPositions()) != 1 || got.GetPositions()[0].GetId() != 7 {
		t.Fatalf("unexpected response: %v", got)
	}
}

func TestListPositions_Errors(t *testing.T) {
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newServer(stubs{err: tc.err}).ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: uuid.NewString()})
			requireCode(t, err, tc.want)
		})
	}
	t.Run("bad uuid", func(t *testing.T) {
		_, err := newServer(stubs{}).ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: "x"})
		requireCode(t, err, codes.InvalidArgument)
	})
}