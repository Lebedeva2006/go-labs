package listpositions_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/usecase/trip/listpositions"
)

func TestExecute(t *testing.T) {
	boom := errors.New("db down")
	tests := []struct {
		name    string
		setup   func(r *MocktripRepository, id uuid.UUID)
		wantLen int
		wantErr error
	}{
		{
			name: "success",
			setup: func(r *MocktripRepository, id uuid.UUID) {
				r.EXPECT().GetByID(gomock.Any(), id.String()).Return(domain.Trip{ID: id}, nil)
				r.EXPECT().ListPositions(gomock.Any(), id.String()).
					Return([]domain.Position{{ID: 1}, {ID: 2}}, nil)
			},
			wantLen: 2,
		},
		{
			name: "trip not found",
			setup: func(r *MocktripRepository, id uuid.UUID) {
				r.EXPECT().GetByID(gomock.Any(), id.String()).Return(domain.Trip{}, domain.ErrTripNotFound)
			},
			wantErr: domain.ErrTripNotFound,
		},
		{
			name: "list fails",
			setup: func(r *MocktripRepository, id uuid.UUID) {
				r.EXPECT().GetByID(gomock.Any(), id.String()).Return(domain.Trip{ID: id}, nil)
				r.EXPECT().ListPositions(gomock.Any(), id.String()).Return(nil, boom)
			},
			wantErr: boom,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewMocktripRepository(gomock.NewController(t))
			id := uuid.New()
			tt.setup(r, id)

			got, err := listpositions.New(r).Execute(context.Background(), id)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got %v, want %v", err, tt.wantErr)
			}
			if len(got) != tt.wantLen {
				t.Errorf("len = %d, want %d", len(got), tt.wantLen)
			}
		})
	}
}
