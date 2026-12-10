package tripevents_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/gateway/tripevents"
	"github.com/Lebedeva2006/go-labs/internal/infra/kafka"
)

type fakeProducer struct {
	topic   string
	key     []byte
	headers []kafka.Header
	value   []byte
	err     error
}

func (f *fakeProducer) Publish(_ context.Context, topic string, key []byte, headers []kafka.Header, value []byte) error {
	f.topic, f.key, f.headers, f.value = topic, key, headers, value
	return f.err
}

type fakeMetrics struct{ results []string }

func (f *fakeMetrics) EventPublished(_ context.Context, eventType, result string) {
	f.results = append(f.results, eventType+":"+result)
}

func header(hs []kafka.Header, key string) string {
	for _, h := range hs {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

func completedTrip() domain.Trip {
	fin := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	return domain.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), Price: 1450,
		Status:    domain.TripStatusCompleted,
		StartedAt: time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC), FinishedAt: &fin,
	}
}

func TestPublishTripCompleted(t *testing.T) {
	prod := &fakeProducer{}
	m := &fakeMetrics{}
	tr := completedTrip()

	if err := tripevents.New(prod, "trip.events.v1", m).PublishTripCompleted(context.Background(), tr); err != nil {
		t.Fatal(err)
	}

	if prod.topic != "trip.events.v1" {
		t.Errorf("topic = %q", prod.topic)
	}
	if string(prod.key) != tr.ID.String() {
		t.Errorf("key = %q, want trip_id %q", prod.key, tr.ID)
	}

	var ev tripevents.TripCompletedEvent
	if err := json.Unmarshal(prod.value, &ev); err != nil {
		t.Fatalf("body is not valid JSON: %v", err)
	}
	if ev.EventType != "trip.completed" || ev.TripID != tr.ID || ev.UserID != tr.UserID ||
		ev.DriverID != tr.DriverID || ev.Price != 1450 {
		t.Errorf("unexpected body: %+v", ev)
	}
	if !ev.FinishedAt.Equal(*tr.FinishedAt) || !ev.StartedAt.Equal(tr.StartedAt) {
		t.Errorf("times mismatch: %+v", ev)
	}

	if got := header(prod.headers, "event_type"); got != "trip.completed" {
		t.Errorf("event_type header = %q", got)
	}
	if got := header(prod.headers, "content-type"); got != "application/json" {
		t.Errorf("content-type header = %q", got)
	}
	if got := header(prod.headers, "event_id"); got != ev.EventID.String() || ev.EventID == uuid.Nil {
		t.Errorf("event_id header %q must equal body event_id %q", got, ev.EventID)
	}

	if len(m.results) != 1 || m.results[0] != "trip.completed:ok" {
		t.Errorf("metrics = %v", m.results)
	}
}

func TestPublishTripCompleted_UniqueEventIDs(t *testing.T) {
	prod := &fakeProducer{}
	pub := tripevents.New(prod, "t", &fakeMetrics{})
	tr := completedTrip()

	_ = pub.PublishTripCompleted(context.Background(), tr)
	first := header(prod.headers, "event_id")
	_ = pub.PublishTripCompleted(context.Background(), tr)
	if second := header(prod.headers, "event_id"); first == second {
		t.Fatal("every event must get a fresh event_id")
	}
}

func TestPublishTripCompleted_Error(t *testing.T) {
	boom := errors.New("broker down")
	prod := &fakeProducer{err: boom}
	m := &fakeMetrics{}

	err := tripevents.New(prod, "t", m).PublishTripCompleted(context.Background(), completedTrip())
	if !errors.Is(err, boom) {
		t.Fatalf("want broker error, got %v", err)
	}
	if len(m.results) != 1 || m.results[0] != "trip.completed:error" {
		t.Fatalf("metrics = %v, want one error", m.results)
	}
}
