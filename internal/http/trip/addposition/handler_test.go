package addposition_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/http/trip/addposition"
)

const (
	codeInvalidRequest = "invalid_request"
	coords             = `"coordinates":{"latitude":59.9,"longitude":30.3}`
	recordedAt         = `"recorded_at":"2026-11-28T12:00:00Z"`
	leakedText         = "connection refused"
)

func TestAddPositionHandler(t *testing.T) {
	noCall := func(*Mockusecase) {}
	ok := func(m *Mockusecase) {
		m.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(domain.Position{ID: 1}, nil)
	}
	fail := func(err error) func(*Mockusecase) {
		return func(m *Mockusecase) {
			m.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(domain.Position{}, err)
		}
	}

	tests := []struct {
		name       string
		body       string
		setup      func(*Mockusecase)
		wantStatus int
		wantCode   string
	}{
		{"success", `{` + coords + `,` + recordedAt + `}`, ok, http.StatusCreated, ""},
		{"trip not found", `{` + coords + `,` + recordedAt + `}`, fail(domain.ErrTripNotFound), http.StatusNotFound, "trip_not_found"},
		{"trip completed", `{` + coords + `,` + recordedAt + `}`, fail(domain.ErrTripCompleted), http.StatusConflict, "trip_completed"},
		{
			"validation error from usecase", `{` + coords + `,` + recordedAt + `}`,
			fail(&domain.ValidationError{Field: "latitude", Reason: "bad"}), http.StatusBadRequest, codeInvalidRequest,
		},
		{"internal error", `{` + coords + `,` + recordedAt + `}`, fail(errors.New(leakedText)), http.StatusInternalServerError, "internal_error"},
		{"malformed json", `{`, noCall, http.StatusBadRequest, codeInvalidRequest},
		{"unknown field", `{"foo":1}`, noCall, http.StatusBadRequest, codeInvalidRequest},
		{"bad recorded_at", `{` + coords + `,"recorded_at":"yesterday"}`, noCall, http.StatusBadRequest, codeInvalidRequest},
		{"no recorded_at", `{` + coords + `}`, noCall, http.StatusBadRequest, codeInvalidRequest},
		{"null recorded_at", `{` + coords + `,"recorded_at":null}`, noCall, http.StatusBadRequest, codeInvalidRequest},
		{"no coordinates", `{` + recordedAt + `}`, noCall, http.StatusBadRequest, codeInvalidRequest},
		{"no latitude", `{"coordinates":{"longitude":1},` + recordedAt + `}`, noCall, http.StatusBadRequest, codeInvalidRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := NewMockusecase(gomock.NewController(t))
			tt.setup(uc)
			id := uuid.New()

			h := addposition.New(uc, slog.New(slog.DiscardHandler))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/trips/"+id.String()+"/positions", bytes.NewBufferString(tt.body))
			rr := httptest.NewRecorder()
			h.Handle(rr, req, id)

			if rr.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d. Body: %s", rr.Code, tt.wantStatus, rr.Body.String())
			}
			if tt.wantCode != "" && !strings.Contains(rr.Body.String(), `"code":"`+tt.wantCode+`"`) {
				t.Errorf("body does not contain code %q: %s", tt.wantCode, rr.Body.String())
			}
			if strings.Contains(rr.Body.String(), leakedText) {
				t.Error("internal error details leaked")
			}
		})
	}
}
