//go:build integration

package tripcommands_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Lebedeva2006/go-labs/internal/consumer/tripcommands"
	"github.com/Lebedeva2006/go-labs/internal/infra/kafka"
	"github.com/Lebedeva2006/go-labs/internal/infra/postgres/transaction"
	repository "github.com/Lebedeva2006/go-labs/internal/repository/trip"
	createuc "github.com/Lebedeva2006/go-labs/internal/usecase/trip/create"
	createfromcommanduc "github.com/Lebedeva2006/go-labs/internal/usecase/trip/createfromcommand"
)

type nopMetrics struct{}

func (nopMetrics) PublishDuration(context.Context, string, time.Duration) {}

type countingMetrics struct {
	mu      sync.Mutex
	results map[string]int
}

func (c *countingMetrics) CommandConsumed(_ context.Context, result string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.results[result]++
}

func (c *countingMetrics) count(result string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.results[result]
}

func envOrSkip(t *testing.T, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Skipf("%s is not set", key)
	}
	return v
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestIntegration_CommandInTopicCreatesTrip(t *testing.T) {
	dbURL := envOrSkip(t, "DATABASE_URL")
	brokers := strings.Split(envOrSkip(t, "BROKER_BROKERS"), ",")
	commandsTopic := envOrSkip(t, "TRIP_COMMANDS_TOPIC")
	dlqTopic := envOrSkip(t, "TRIP_COMMANDS_DLQ_TOPIC")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tx := transaction.NewTxManager(pool)
	trips := repository.NewTripRepository(pool, 5*time.Second)
	history := repository.NewTripStatusHistoryRepository(pool, 5*time.Second)
	inbox := repository.NewProcessedCommandsRepository(pool, 5*time.Second)
	createUC := createuc.New(trips, history, tx, tripMetricsStub{}, log)
	cmdUC := createfromcommanduc.New(createUC, inbox, tx)

	producer, err := kafka.NewProducer(brokers, nopMetrics{})
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close(context.Background())

	m := &countingMetrics{results: map[string]int{}}
	handler := tripcommands.New(cmdUC, producer, dlqTopic, m, log)

	consumer, err := kafka.NewConsumer(kafka.ConsumerConfig{
		Brokers: brokers, Group: "it-" + uuid.NewString(), Topic: commandsTopic,
		Concurrency: 2, FromEnd: true,
	}, handler.Handle, log)
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()

	done := make(chan struct{})
	go func() { defer close(done); consumer.Run(ctx) }()
	defer func() { cancel(); <-done }()

	select {
	case <-consumer.Ready():
	case <-time.After(30 * time.Second):
		t.Fatal("consumer did not get partitions")
	}

	driver, user, cmd := uuid.New(), uuid.New(), uuid.New()
	body := []byte(`{"command_id":"` + cmd.String() + `","user_id":"` + user.String() + `","driver_id":"` + driver.String() +
		`","start_point":{"latitude":59.9,"longitude":30.3},"end_point":{"latitude":59.8,"longitude":30.4},"price":500,"issued_at":"2026-08-24T12:00:00Z"}`)
	hdr := []kafka.Header{{Key: "content-type", Value: []byte("application/json")}}

	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM trips WHERE driver_id = $1`, driver)
	})

	count := func() int {
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM trips WHERE driver_id = $1`, driver).Scan(&n)
		return n
	}

	if err := producer.Publish(ctx, commandsTopic, []byte(driver.String()), hdr, body); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "trip to appear in the database", func() bool { return count() == 1 })

	if err := producer.Publish(ctx, commandsTopic, []byte(driver.String()), hdr, body); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "duplicate to be recognised", func() bool { return m.count(tripcommands.ResultDuplicate) == 1 })

	if n := count(); n != 1 {
		t.Fatalf("trips for driver = %d, want 1 after duplicate delivery", n)
	}
	if m.count(tripcommands.ResultDLQ) != 0 {
		t.Fatal("a duplicate must not go to DLQ")
	}
}

type tripMetricsStub struct{}

func (tripMetricsStub) TripCreated(context.Context)   {}
func (tripMetricsStub) TripCompleted(context.Context) {}
