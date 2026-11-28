package listpositions_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/http/trip/listpositions"
)

func TestListPositionsHandler(t *testing.T) {
	id := uuid.New()
	tests := []struct {
		name       string
		ret        []domain.Position
		err        error
		wantStatus int
		wantBody   string
	}{
		{"success", []domain.Position{{ID: 1, TripID: id}}, nil, http.StatusOK, `"positions":[`},
		{"empty route is [] not null", []domain.Position{}, nil, http.StatusOK, `"positions":[]`},
		{"not found", nil, domain.ErrTripNotFound, http.StatusNotFound, `"code":"trip_not_found"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecase(gomock.NewController(t))
			uc.EXPECT().Execute(gomock.Any(), id).Return(tt.ret, tt.err)

			h := listpositions.New(uc, slog.New(slog.DiscardHandler))
			rr := httptest.NewRecorder()
			h.Handle(rr, httptest.NewRequest(http.MethodGet, "/api/v1/trips/"+id.String()+"/positions", nil), id)

			if rr.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rr.Code, tt.wantStatus)
			}
			if !strings.Contains(rr.Body.String(), tt.wantBody) {
				t.Errorf("body %q does not contain %q", rr.Body.String(), tt.wantBody)
			}
		})
	}
}
