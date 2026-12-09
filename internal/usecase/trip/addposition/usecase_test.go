package addposition_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/model"
	"github.com/Lebedeva2006/go-labs/internal/usecase/trip/addposition"
)

const (
	caseSuccess       = "success"
	caseCompleted     = "trip completed"
	caseNotFound      = "trip not found"
	caseFuture        = "recorded_at too far in the future"
	caseAddFails      = "add position fails"
	caseTouchFails    = "touch last position fails"
	futureOffset      = 2 * time.Minute
	testLatitude      = 59.9
	testLongitude     = 30.3
	savedPositionID   = int64(42)
	fieldRecordedAt   = "recorded_at"
	errMsgRepoFailure = "db down"
)

func runTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

func newInput(tripID uuid.UUID, recordedAt time.Time) model.AddPositionInput {
	return model.AddPositionInput{
		TripID:     tripID,
		Coords:     domain.Coordinates{Latitude: testLatitude, Longitude: testLongitude},
		RecordedAt: recordedAt,
	}
}

func activeTrip(trips *MocktripRepository, id uuid.UUID) {
	trips.EXPECT().GetByID(gomock.Any(), id.String()).
		Return(domain.Trip{ID: id, Status: domain.TripStatusActive}, nil)
}

func TestExecute(t *testing.T) {
	boom := errors.New(errMsgRepoFailure)

	tests := []struct {
		name       string
		recordedAt time.Time
		setup      func(trips *MocktripRepository, tx *MocktxManager, m *Mockmetrics, c *Mockcanceller, id uuid.UUID)
		wantErr    error
		wantField  string
	}{
		{
			name:       caseSuccess,
			recordedAt: time.Now().UTC(),
			setup: func(trips *MocktripRepository, tx *MocktxManager, m *Mockmetrics, c *Mockcanceller, id uuid.UUID) {
				tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
				activeTrip(trips, id)
				trips.EXPECT().AddPosition(gomock.Any(), gomock.Any()).
					Return(domain.Position{ID: savedPositionID, TripID: id}, nil)
				trips.EXPECT().TouchLastPosition(gomock.Any(), id.String(), gomock.Any()).Return(nil)
				m.EXPECT().PositionSaved(gomock.Any())
				c.EXPECT().Cancel(id)
			},
		},
		{
			name:       caseCompleted,
			recordedAt: time.Now().UTC(),
			setup: func(trips *MocktripRepository, tx *MocktxManager, _ *Mockmetrics, _ *Mockcanceller, id uuid.UUID) {
				tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
				trips.EXPECT().GetByID(gomock.Any(), id.String()).
					Return(domain.Trip{ID: id, Status: domain.TripStatusCompleted}, nil)
			},
			wantErr: domain.ErrTripCompleted,
		},
		{
			name:       caseNotFound,
			recordedAt: time.Now().UTC(),
			setup: func(trips *MocktripRepository, tx *MocktxManager, _ *Mockmetrics, _ *Mockcanceller, id uuid.UUID) {
				tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
				trips.EXPECT().GetByID(gomock.Any(), id.String()).Return(domain.Trip{}, domain.ErrTripNotFound)
			},
			wantErr: domain.ErrTripNotFound,
		},
		{
			name:       caseFuture,
			recordedAt: time.Now().UTC().Add(futureOffset),
			setup:      func(*MocktripRepository, *MocktxManager, *Mockmetrics, *Mockcanceller, uuid.UUID) {},
			wantField:  fieldRecordedAt,
		},
		{
			name:       caseAddFails,
			recordedAt: time.Now().UTC(),
			setup: func(trips *MocktripRepository, tx *MocktxManager, _ *Mockmetrics, _ *Mockcanceller, id uuid.UUID) {
				tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
				activeTrip(trips, id)
				trips.EXPECT().AddPosition(gomock.Any(), gomock.Any()).Return(domain.Position{}, boom)
			},
			wantErr: boom,
		},
		{
			name:       caseTouchFails,
			recordedAt: time.Now().UTC(),
			setup: func(trips *MocktripRepository, tx *MocktxManager, _ *Mockmetrics, _ *Mockcanceller, id uuid.UUID) {
				tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(runTx)
				activeTrip(trips, id)
				trips.EXPECT().AddPosition(gomock.Any(), gomock.Any()).
					Return(domain.Position{ID: savedPositionID, TripID: id}, nil)
				trips.EXPECT().TouchLastPosition(gomock.Any(), id.String(), gomock.Any()).Return(boom)
			},
			wantErr: boom,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			trips := NewMocktripRepository(ctrl)
			tx := NewMocktxManager(ctrl)
			m := NewMockmetrics(ctrl)
			c := NewMockcanceller(ctrl)
			id := uuid.New()
			tt.setup(trips, tx, m, c, id)

			got, err := addposition.New(trips, tx, m, c).Execute(context.Background(), newInput(id, tt.recordedAt))

			if tt.wantField != "" {
				var ve *domain.ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("want *ValidationError, got %v", err)
				}
				if ve.Field != tt.wantField {
					t.Errorf("Field = %q, want %q", ve.Field, tt.wantField)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got error %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && got.ID != savedPositionID {
				t.Errorf("position id = %d, want %d", got.ID, savedPositionID)
			}
		})
	}
}
