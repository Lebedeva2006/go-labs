package push_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Lebedeva2006/go-labs/internal/gateway/push"
)

const timeout = time.Second

func TestRequestPosition_Success(t *testing.T) {
	tripID, driverID := uuid.New(), uuid.New()
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/push" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	if err := push.New(srv.URL, timeout).RequestPosition(context.Background(), tripID, driverID); err != nil {
		t.Fatal(err)
	}
	if got["kind"] != "REQUEST_POSITION" || got["recipient_id"] != driverID.String() {
		t.Errorf("unexpected body: %v", got)
	}
	if data, _ := got["data"].(map[string]any); data["trip_id"] != tripID.String() {
		t.Errorf("trip_id missing: %v", got)
	}
}

func TestRequestPosition_StatusErrors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		wantClient bool
	}{
		{"bad request", http.StatusBadRequest, true},
		{"rate limited", http.StatusTooManyRequests, true},
		{"unavailable", http.StatusServiceUnavailable, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()

			err := push.New(srv.URL, timeout).RequestPosition(context.Background(), uuid.New(), uuid.New())

			var se *push.StatusError
			if !errors.As(err, &se) || se.Code != tt.status {
				t.Fatalf("want StatusError %d, got %v", tt.status, err)
			}
			if se.IsClientError() != tt.wantClient {
				t.Errorf("IsClientError = %v, want %v", se.IsClientError(), tt.wantClient)
			}
		})
	}
}

func TestRequestPosition_TransportError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()

	err := push.New(url, timeout).RequestPosition(context.Background(), uuid.New(), uuid.New())
	if !errors.Is(err, push.ErrTransport) {
		t.Fatalf("want ErrTransport, got %v", err)
	}
}

func TestRequestPosition_Timeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)

	err := push.New(srv.URL, 50*time.Millisecond).RequestPosition(context.Background(), uuid.New(), uuid.New())
	if !errors.Is(err, push.ErrTransport) {
		t.Fatalf("want ErrTransport on timeout, got %v", err)
	}
}
