package addposition

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/http/response"
	"github.com/Lebedeva2006/go-labs/internal/http/trip/convert"
	"github.com/Lebedeva2006/go-labs/internal/model"
)

type request struct {
	Coordinates *point     `json:"coordinates"`
	RecordedAt  *time.Time `json:"recorded_at"`
}

type point struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func required(field string) error {
	return &domain.ValidationError{Field: field, Reason: "is required"}
}

func toInput(tripID uuid.UUID, r request) (model.AddPositionInput, error) {
	switch {
	case r.Coordinates == nil || r.Coordinates.Latitude == nil || r.Coordinates.Longitude == nil:
		return model.AddPositionInput{}, required("coordinates")
	case r.RecordedAt == nil:
		return model.AddPositionInput{}, required("recorded_at")
	}
	return model.AddPositionInput{
		TripID:     tripID,
		Coords:     domain.Coordinates{Latitude: *r.Coordinates.Latitude, Longitude: *r.Coordinates.Longitude},
		RecordedAt: *r.RecordedAt,
	}, nil
}

type Handler struct {
	uc  usecase
	log *slog.Logger
}

func New(uc usecase, log *slog.Logger) *Handler { return &Handler{uc: uc, log: log} }

func (h *Handler) Handle(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var req request
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		response.Error(w, r, h.log, &domain.ValidationError{Field: "body", Reason: "malformed JSON, unknown fields or bad recorded_at"})
		return
	}
	in, err := toInput(id, req)
	if err != nil {
		response.Error(w, r, h.log, err)
		return
	}
	p, err := h.uc.Execute(r.Context(), in)
	if err != nil {
		response.Error(w, r, h.log, err)
		return
	}
	response.JSON(w, http.StatusCreated, convert.ToAPIPosition(p))
}
