package create_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/http/trip/create"
)

const codeInvalidRequest = "invalid_request"

func TestCreateHandler(t *testing.T) {
	const (
		userID   = `"user_id": "550e8400-e29b-41d4-a716-446655440000"`
		driverID = `"driver_id": "550e8400-e29b-41d4-a716-446655440001"`
		points   = `"start_point": {"latitude": 1, "longitude": 1}, "end_point": {"latitude": 1, "longitude": 1}`
	)

	validJSON := `{
		"user_id": "550e8400-e29b-41d4-a716-446655440000",
		"driver_id": "550e8400-e29b-41d4-a716-446655440001",
		"start_point": {"latitude": 59.9, "longitude": 30.3},
		"end_point": {"latitude": 59.8, "longitude": 30.4},
		"price": 100
	}`

	noCall := func(*Mockusecase) {}

	tests := []struct {
		name       string
		body       string
		mockSetup  func(*Mockusecase)
		wantStatus int
		wantCode   string
	}{
		{
			name: "success",
			body: validJSON,
			mockSetup: func(m *Mockusecase) {
				m.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(domain.Trip{}, nil)
			},
			wantStatus: http.StatusCreated,
		},
		{
			name: "zero values are valid",
			body: `{` + userID + `,` + driverID + `,
				"start_point": {"latitude": 0, "longitude": 0},
				"end_point": {"latitude": 0, "longitude": 0},
				"price": 0}`,
			mockSetup: func(m *Mockusecase) {
				m.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(domain.Trip{}, nil)
			},
			wantStatus: http.StatusCreated,
		},
		{
			name: "driver busy",
			body: validJSON,
			mockSetup: func(m *Mockusecase) {
				m.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(domain.Trip{}, domain.ErrDriverBusy)
			},
			wantStatus: http.StatusConflict,
			wantCode:   "driver_busy",
		},
		{
			name: "internal error hides details",
			body: validJSON,
			mockSetup: func(m *Mockusecase) {
				m.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(domain.Trip{}, errors.New("connection refused"))
			},
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal_error",
		},
		{
			name:       "malformed JSON",
			body:       `{"user_id": "broken`,
			mockSetup:  noCall,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeInvalidRequest,
		},
		{
			name:       "unknown fields",
			body:       `{"unknown": "field"}`,
			mockSetup:  noCall,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeInvalidRequest,
		},
		{
			name:       "no price",
			body:       `{` + userID + `,` + driverID + `,` + points + `}`,
			mockSetup:  noCall,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeInvalidRequest,
		},
		{
			name:       "null price",
			body:       `{` + userID + `,` + driverID + `,` + points + `,"price": null}`,
			mockSetup:  noCall,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeInvalidRequest,
		},
		{
			name:       "no user_id",
			body:       `{` + driverID + `,` + points + `,"price": 1}`,
			mockSetup:  noCall,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeInvalidRequest,
		},
		{
			name: "no start_point",
			body: `{` + userID + `,` + driverID + `,
				"end_point": {"latitude": 1, "longitude": 1}, "price": 1}`,
			mockSetup:  noCall,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeInvalidRequest,
		},
		{
			name: "start_point without latitude",
			body: `{` + userID + `,` + driverID + `,
				"start_point": {"longitude": 1},
				"end_point": {"latitude": 1, "longitude": 1}, "price": 1}`,
			mockSetup:  noCall,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeInvalidRequest,
		},
		{
			name: "end_point null longitude",
			body: `{` + userID + `,` + driverID + `,
				"start_point": {"latitude": 1, "longitude": 1},
				"end_point": {"latitude": 1, "longitude": null}, "price": 1}`,
			mockSetup:  noCall,
			wantStatus: http.StatusBadRequest,
			wantCode:   codeInvalidRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockUC := NewMockusecase(ctrl)
			tt.mockSetup(mockUC)

			h := create.New(mockUC, slog.New(slog.DiscardHandler))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/trips", bytes.NewBufferString(tt.body))
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()

			h.Handle(rr, req)

			if rr.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d. Body: %s", rr.Code, tt.wantStatus, rr.Body.String())
			}
			if tt.wantCode != "" && !strings.Contains(rr.Body.String(), `"code":"`+tt.wantCode+`"`) {
				t.Errorf("body does not contain code %q: %s", tt.wantCode, rr.Body.String())
			}
			if tt.wantStatus == http.StatusInternalServerError && strings.Contains(rr.Body.String(), "connection refused") {
				t.Error("internal error details leaked into response")
			}
		})
	}
}
