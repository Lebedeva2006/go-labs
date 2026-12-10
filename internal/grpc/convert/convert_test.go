package convert_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	tripv1 "github.com/Lebedeva2006/go-labs/internal/generated/trip/v1"
	"github.com/Lebedeva2006/go-labs/internal/grpc/convert"
)

func fullTrip() domain.Trip {
	fin := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	last := time.Date(2026, 8, 24, 12, 10, 0, 0, time.UTC)
	return domain.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		StartPoint: domain.Coordinates{Latitude: 59.9398, Longitude: 30.3146},
		EndPoint:   domain.Coordinates{Latitude: 59.929, Longitude: 30.3626},
		Price:      1450, Status: domain.TripStatusCompleted,
		StartedAt:  time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC),
		FinishedAt: &fin, LastPositionAt: &last,
	}
}

func TestTripRoundTrip(t *testing.T) {
	in := fullTrip()
	out, err := convert.ToDomainTrip(convert.ToProtoTrip(in))
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != in.ID || out.UserID != in.UserID || out.DriverID != in.DriverID ||
		out.StartPoint != in.StartPoint || out.EndPoint != in.EndPoint ||
		out.Price != in.Price || out.Status != in.Status || !out.StartedAt.Equal(in.StartedAt) {
		t.Fatalf("round trip mismatch:\n in: %+v\nout: %+v", in, out)
	}
	if out.FinishedAt == nil || !out.FinishedAt.Equal(*in.FinishedAt) {
		t.Fatalf("finished_at lost: %v", out.FinishedAt)
	}
	if out.LastPositionAt == nil || !out.LastPositionAt.Equal(*in.LastPositionAt) {
		t.Fatalf("last_position_at lost: %v", out.LastPositionAt)
	}
}

func TestTripNilAndZeroTimes(t *testing.T) {
	in := fullTrip()
	in.FinishedAt, in.LastPositionAt, in.StartedAt = nil, nil, time.Time{}
	in.Status = domain.TripStatusActive

	p := convert.ToProtoTrip(in)
	if p.GetFinishedAt() != nil || p.GetLastPositionAt() != nil || p.GetStartedAt() != nil {
		t.Fatalf("nil/zero times must become nil timestamps: %v", p)
	}

	out, err := convert.ToDomainTrip(p)
	if err != nil {
		t.Fatal(err)
	}
	if out.FinishedAt != nil || out.LastPositionAt != nil || !out.StartedAt.IsZero() {
		t.Fatalf("nil timestamps must stay nil/zero: %+v", out)
	}

	zero := time.Time{}
	in.FinishedAt = &zero
	if convert.ToProtoTrip(in).GetFinishedAt() != nil {
		t.Fatal("pointer to zero time must become nil timestamp")
	}
}

func TestToDomainTrip_Errors(t *testing.T) {
	if _, err := convert.ToDomainTrip(nil); err == nil {
		t.Fatal("nil trip must fail")
	}
	p := convert.ToProtoTrip(fullTrip())
	p.Status = tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	if _, err := convert.ToDomainTrip(p); err == nil {
		t.Fatal("unspecified status must fail")
	}
	p = convert.ToProtoTrip(fullTrip())
	p.Id = "not-a-uuid"
	if _, err := convert.ToDomainTrip(p); err == nil {
		t.Fatal("bad id must fail")
	}
}

func TestPositionRoundTrip(t *testing.T) {
	in := domain.Position{
		ID: 42, TripID: uuid.New(),
		Coords:     domain.Coordinates{Latitude: 1.5, Longitude: -2.5},
		RecordedAt: time.Date(2026, 8, 24, 12, 5, 0, 0, time.UTC),
	}
	out, err := convert.ToDomainPosition(convert.ToProtoPosition(in))
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != in.ID || out.TripID != in.TripID || out.Coords != in.Coords || !out.RecordedAt.Equal(in.RecordedAt) {
		t.Fatalf("round trip mismatch: %+v vs %+v", in, out)
	}
	if _, err := convert.ToDomainPosition(nil); err == nil {
		t.Fatal("nil position must fail")
	}
}

func TestCoordinates(t *testing.T) {
	if _, ok := convert.ToDomainCoordinates(nil); ok {
		t.Fatal("nil coordinates must report ok=false")
	}
	c, ok := convert.ToDomainCoordinates(&tripv1.Coordinates{Latitude: 1, Longitude: 2})
	if !ok || c.Latitude != 1 || c.Longitude != 2 {
		t.Fatalf("unexpected: %+v %v", c, ok)
	}
}

func TestStatus(t *testing.T) {
	for _, s := range []domain.TripStatus{domain.TripStatusActive, domain.TripStatusCompleted} {
		back, err := convert.ToDomainStatus(convert.ToProtoStatus(s))
		if err != nil || back != s {
			t.Fatalf("status %q: back=%q err=%v", s, back, err)
		}
	}
	if convert.ToProtoStatus("weird") != tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED {
		t.Fatal("unknown domain status must map to UNSPECIFIED")
	}
}

func TestParseID(t *testing.T) {
	id := uuid.New()
	got, err := convert.ParseID("trip_id", id.String())
	if err != nil || got != id {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, bad := range []string{"", "zzz"} {
		if _, err := convert.ParseID("trip_id", bad); err == nil {
			t.Fatalf("%q must fail", bad)
		}
	}
}
