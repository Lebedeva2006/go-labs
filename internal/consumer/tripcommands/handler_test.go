package tripcommands_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Lebedeva2006/go-labs/internal/consumer/tripcommands"
	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/infra/kafka"
	"github.com/Lebedeva2006/go-labs/internal/model"
	"github.com/Lebedeva2006/go-labs/internal/usecase/trip/createfromcommand"
)

type fakeProcessor struct {
	seen    map[uuid.UUID]bool
	drivers map[uuid.UUID]bool
	created []model.CreateTripInput
	err     error
}

func newProcessor() *fakeProcessor {
	return &fakeProcessor{seen: map[uuid.UUID]bool{}, drivers: map[uuid.UUID]bool{}}
}

func (f *fakeProcessor) Execute(_ context.Context, id uuid.UUID, in model.CreateTripInput) (createfromcommand.Result, error) {
	if f.err != nil {
		return createfromcommand.Result{}, f.err
	}
	if f.seen[id] {
		return createfromcommand.Result{Duplicate: true}, nil
	}
	candidate := domain.Trip{
		UserID: in.UserID, DriverID: in.DriverID,
		StartPoint: in.StartPoint, EndPoint: in.EndPoint, Price: in.Price,
	}
	if err := candidate.Validate(); err != nil {
		return createfromcommand.Result{}, err
	}
	if f.drivers[in.DriverID] {
		return createfromcommand.Result{}, domain.ErrDriverBusy
	}
	f.seen[id], f.drivers[in.DriverID] = true, true
	f.created = append(f.created, in)
	return createfromcommand.Result{Trip: domain.Trip{ID: uuid.New()}}, nil
}

type dlqMessage struct {
	topic   string
	key     []byte
	headers []kafka.Header
	value   []byte
}

type fakeDLQ struct {
	msgs []dlqMessage
	err  error
}

func (f *fakeDLQ) Publish(_ context.Context, topic string, key []byte, headers []kafka.Header, value []byte) error {
	if f.err != nil {
		return f.err
	}
	f.msgs = append(f.msgs, dlqMessage{topic, key, headers, value})
	return nil
}

type fakeMetrics struct{ results []string }

func (f *fakeMetrics) CommandConsumed(_ context.Context, result string) {
	f.results = append(f.results, result)
}

func newHandler(uc *fakeProcessor, dlq *fakeDLQ, m *fakeMetrics) *tripcommands.Handler {
	return tripcommands.New(uc, dlq, "trip.commands.v1.dlq", m, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func commandJSON(commandID, driverID uuid.UUID) []byte {
	return []byte(`{
  "command_id": "` + commandID.String() + `",
  "user_id": "` + uuid.NewString() + `",
  "driver_id": "` + driverID.String() + `",
  "start_point": {"latitude": 59.9398, "longitude": 30.3146},
  "end_point":   {"latitude": 59.9290, "longitude": 30.3626},
  "price": 1450,
  "issued_at": "2026-08-24T12:00:00Z",
  "some_future_field": true
}`)
}

func message(offset int64, key, value []byte) kafka.Message {
	return kafka.Message{
		Topic: "trip.commands.v1", Partition: 2, Offset: offset, Key: key, Value: value,
		Headers: []kafka.Header{{Key: "content-type", Value: []byte("application/json")}},
	}
}

func header(hs []kafka.Header, key string) string {
	for _, h := range hs {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

func TestHandle_ValidCommandCreatesTrip(t *testing.T) {
	uc, dlq, m := newProcessor(), &fakeDLQ{}, &fakeMetrics{}
	driver := uuid.New()

	if err := newHandler(uc, dlq, m).Handle(context.Background(), message(0, []byte(driver.String()), commandJSON(uuid.New(), driver))); err != nil {
		t.Fatal(err)
	}
	if len(uc.created) != 1 || uc.created[0].DriverID != driver || uc.created[0].Price != 1450 {
		t.Fatalf("trip not created from command: %+v", uc.created)
	}
	if len(dlq.msgs) != 0 {
		t.Fatal("valid command must not go to DLQ")
	}
	if len(m.results) != 1 || m.results[0] != tripcommands.ResultOK {
		t.Fatalf("metrics = %v", m.results)
	}
}

func TestHandle_DuplicateCreatesNoSecondTripAndNoDLQ(t *testing.T) {
	uc, dlq, m := newProcessor(), &fakeDLQ{}, &fakeMetrics{}
	h := newHandler(uc, dlq, m)
	driver, cmd := uuid.New(), uuid.New()
	body := commandJSON(cmd, driver)

	for i := range 2 {
		if err := h.Handle(context.Background(), message(int64(i), []byte(driver.String()), body)); err != nil {
			t.Fatal(err)
		}
	}
	if len(uc.created) != 1 {
		t.Fatalf("created %d trips, want 1", len(uc.created))
	}
	if len(dlq.msgs) != 0 {
		t.Fatal("a duplicate is normal at-least-once delivery, it must not go to DLQ")
	}
	if got := m.results; len(got) != 2 || got[0] != tripcommands.ResultOK || got[1] != tripcommands.ResultDuplicate {
		t.Fatalf("metrics = %v, want [ok duplicate]", got)
	}
}

func TestHandle_BrokenMessageGoesToDLQWithHeaders(t *testing.T) {
	uc, dlq, m := newProcessor(), &fakeDLQ{}, &fakeMetrics{}
	h := newHandler(uc, dlq, m)

	cases := map[string]struct {
		value  []byte
		reason string
	}{
		"not json":         {[]byte(`{broken`), "invalid_json"},
		"wrong field type": {[]byte(`{"command_id": 123}`), "invalid_json"},
		"missing fields":   {[]byte(`{"command_id": "` + uuid.NewString() + `"}`), "validation_failed"},
		"nil command id":   {[]byte(`{"command_id": "00000000-0000-0000-0000-000000000000"}`), "validation_failed"},
	}
	offset := int64(10)
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			before := len(dlq.msgs)
			key := []byte("some-key")
			offset++
			if err := h.Handle(context.Background(), message(offset, key, tc.value)); err != nil {
				t.Fatalf("handler must swallow the message after DLQ write, got %v", err)
			}
			if len(dlq.msgs) != before+1 {
				t.Fatal("message must be written to DLQ")
			}
			got := dlq.msgs[len(dlq.msgs)-1]
			if got.topic != "trip.commands.v1.dlq" {
				t.Errorf("dlq topic = %q", got.topic)
			}
			if string(got.value) != string(tc.value) || string(got.key) != string(key) {
				t.Error("message must travel to DLQ as is (key and value)")
			}
			if got.headers == nil || header(got.headers, "content-type") != "application/json" {
				t.Error("original headers must be preserved")
			}
			if header(got.headers, "dlq.reason") != tc.reason {
				t.Errorf("dlq.reason = %q, want %q", header(got.headers, "dlq.reason"), tc.reason)
			}
			for _, k := range []string{"dlq.error", "dlq.original_topic", "dlq.original_partition", "dlq.original_offset", "dlq.occurred_at"} {
				if header(got.headers, k) == "" {
					t.Errorf("header %s is empty", k)
				}
			}
			if header(got.headers, "dlq.original_topic") != "trip.commands.v1" ||
				header(got.headers, "dlq.original_partition") != "2" ||
				header(got.headers, "dlq.original_offset") != strconv.FormatInt(offset, 10) {
				t.Error("original coordinates are wrong")
			}
			if _, err := time.Parse(time.RFC3339, header(got.headers, "dlq.occurred_at")); err != nil {
				t.Errorf("dlq.occurred_at is not RFC3339: %v", err)
			}
		})
	}
}

func TestHandle_BrokenMessageDoesNotBlockTheNextOne(t *testing.T) {
	uc, dlq, m := newProcessor(), &fakeDLQ{}, &fakeMetrics{}
	h := newHandler(uc, dlq, m)
	driver := uuid.New()

	if err := h.Handle(context.Background(), message(0, nil, []byte(`garbage`))); err != nil {
		t.Fatal(err)
	}
	if err := h.Handle(context.Background(), message(1, []byte(driver.String()), commandJSON(uuid.New(), driver))); err != nil {
		t.Fatal(err)
	}
	if len(dlq.msgs) != 1 || len(uc.created) != 1 {
		t.Fatalf("dlq=%d created=%d, want 1 and 1", len(dlq.msgs), len(uc.created))
	}
	if got := m.results; len(got) != 2 || got[0] != tripcommands.ResultDLQ || got[1] != tripcommands.ResultOK {
		t.Fatalf("metrics = %v, want [dlq ok]", got)
	}
}

func TestHandle_DriverBusyIsConflictAndGoesToDLQ(t *testing.T) {
	uc, dlq, m := newProcessor(), &fakeDLQ{}, &fakeMetrics{}
	h := newHandler(uc, dlq, m)
	driver := uuid.New()

	_ = h.Handle(context.Background(), message(0, nil, commandJSON(uuid.New(), driver)))
	if err := h.Handle(context.Background(), message(1, nil, commandJSON(uuid.New(), driver))); err != nil {
		t.Fatal(err)
	}
	if len(dlq.msgs) != 1 || header(dlq.msgs[0].headers, "dlq.reason") != "driver_busy" {
		t.Fatalf("a new command for a busy driver is a conflict and must go to DLQ: %+v", dlq.msgs)
	}
}

func TestHandle_UnexpectedErrorGoesToDLQ(t *testing.T) {
	uc, dlq, m := newProcessor(), &fakeDLQ{}, &fakeMetrics{}
	uc.err = errors.New("db is down")
	driver := uuid.New()

	if err := newHandler(uc, dlq, m).Handle(context.Background(), message(0, nil, commandJSON(uuid.New(), driver))); err != nil {
		t.Fatal(err)
	}
	if len(dlq.msgs) != 1 || header(dlq.msgs[0].headers, "dlq.reason") != "internal_error" {
		t.Fatalf("unexpected error must go to DLQ as internal_error: %+v", dlq.msgs)
	}
}

func TestHandle_DLQFailureIsReturned(t *testing.T) {
	uc, dlq, m := newProcessor(), &fakeDLQ{err: errors.New("dlq broker down")}, &fakeMetrics{}

	err := newHandler(uc, dlq, m).Handle(context.Background(), message(0, nil, []byte(`garbage`)))
	if err == nil {
		t.Fatal("if DLQ write fails the handler must return an error so the offset is not committed")
	}
	if len(m.results) != 0 {
		t.Fatalf("no result must be recorded when the message was not saved: %v", m.results)
	}
}
