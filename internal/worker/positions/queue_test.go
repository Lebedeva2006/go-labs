package positions_test

import (
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/worker/positions"
)

func trip() domain.StaleTrip { return domain.StaleTrip{ID: uuid.New(), DriverID: uuid.New()} }

func TestQueue_DuplicateNotQueuedTwice(t *testing.T) {
	q := positions.NewQueue(10)
	tr := trip()
	if r := q.Enqueue(tr, trace.SpanContext{}); r != positions.ResultQueued {
		t.Fatalf("first = %s", r)
	}
	if r := q.Enqueue(tr, trace.SpanContext{}); r != positions.ResultDuplicate {
		t.Fatalf("second = %s, want duplicate", r)
	}
	if q.Len() != 1 {
		t.Fatalf("len = %d, want 1", q.Len())
	}
}

func TestQueue_FullDropsWithoutBlocking(t *testing.T) {
	q := positions.NewQueue(2)
	q.Enqueue(trip(), trace.SpanContext{})
	q.Enqueue(trip(), trace.SpanContext{})
	if r := q.Enqueue(trip(), trace.SpanContext{}); r != positions.ResultDropped {
		t.Fatalf("got %s, want dropped", r)
	}
}
