package trip

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPosition_Validate(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		mutate    func(*Position)
		wantField string
	}{
		{"valid", func(p *Position) {}, ""},
		{"recorded in the past", func(p *Position) { p.RecordedAt = now.Add(-time.Hour) }, ""},
		{"future within skew (30s)", func(p *Position) { p.RecordedAt = now.Add(30 * time.Second) }, ""},
		{"future exactly at skew (1m)", func(p *Position) { p.RecordedAt = now.Add(time.Minute) }, ""},
		{"future beyond skew (2m)", func(p *Position) { p.RecordedAt = now.Add(2 * time.Minute) }, "recorded_at"},
		{"latitude too high", func(p *Position) { p.Coords.Latitude = 91 }, fieldLatitude},
		{"latitude too low", func(p *Position) { p.Coords.Latitude = -91 }, fieldLatitude},
		{"longitude too high", func(p *Position) { p.Coords.Longitude = 181 }, fieldLongitude},
		{"longitude too low", func(p *Position) { p.Coords.Longitude = -181 }, fieldLongitude},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Position{
				TripID:     uuid.New(),
				Coords:     Coordinates{Latitude: 59.9, Longitude: 30.3},
				RecordedAt: now,
			}
			tt.mutate(&p)

			err := p.Validate(now)

			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("expected *ValidationError, got %v", err)
			}
			if ve.Field != tt.wantField {
				t.Errorf("Field = %q, want %q", ve.Field, tt.wantField)
			}
		})
	}
}

func TestTrip_AcceptsPositions(t *testing.T) {
	tests := []struct {
		name    string
		status  TripStatus
		wantErr error
	}{
		{"active accepts", TripStatusActive, nil},
		{"completed rejects", TripStatusCompleted, ErrTripCompleted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Trip{Status: tt.status}.AcceptsPositions()
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got %v, want %v", err, tt.wantErr)
			}
		})
	}
}
