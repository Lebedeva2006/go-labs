package telemetry

import (
	"context"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const attrResult = "result"

type Metrics struct {
	created          metric.Int64Counter
	completed        metric.Int64Counter
	positionsSaved   metric.Int64Counter
	staleChecks      metric.Int64Counter
	positionRequests metric.Int64Counter
	requestDuration  metric.Float64Histogram
	workersActive    metric.Int64UpDownCounter
	eventsPublished  metric.Int64Counter
	publishDuration  metric.Float64Histogram
	commandsConsumed metric.Int64Counter
	lastLag          atomic.Int64
}

func NewMetrics() (*Metrics, error) {
	m := otel.Meter("trip-service")

	c, err := m.Int64Counter("tripgo.trips.created", metric.WithDescription("Number of created trips"))
	if err != nil {
		return nil, err
	}
	d, err := m.Int64Counter("tripgo.trips.completed", metric.WithDescription("Number of completed trips"))
	if err != nil {
		return nil, err
	}
	p, err := m.Int64Counter("tripgo.positions.saved", metric.WithDescription("Number of saved trip positions"))
	if err != nil {
		return nil, err
	}
	sc, err := m.Int64Counter("tripgo.stale_checks")
	if err != nil {
		return nil, err
	}
	pr, err := m.Int64Counter("tripgo.position_requests")
	if err != nil {
		return nil, err
	}
	rd, err := m.Float64Histogram("tripgo.position_requests.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	wa, err := m.Int64UpDownCounter("tripgo.position_requests.workers.active")
	if err != nil {
		return nil, err
	}

	ep, err := m.Int64Counter("tripgo.events.published",
		metric.WithDescription("Published events; result=error means the event is lost"))
	if err != nil {
		return nil, err
	}
	pd, err := m.Float64Histogram("messaging.publish.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}

	cc, err := m.Int64Counter("tripgo.commands.consumed",
		metric.WithDescription("Outcome of command processing: ok, duplicate or dlq"))
	if err != nil {
		return nil, err
	}

	return &Metrics{created: c, completed: d, positionsSaved: p, staleChecks: sc, positionRequests: pr, requestDuration: rd, workersActive: wa, eventsPublished: ep, publishDuration: pd, commandsConsumed: cc}, nil
}

func (m *Metrics) TripCreated(ctx context.Context) {
	m.created.Add(ctx, 1)
}

func (m *Metrics) TripCompleted(ctx context.Context) {
	m.completed.Add(ctx, 1)
}

func (m *Metrics) PositionSaved(ctx context.Context) {
	m.positionsSaved.Add(ctx, 1)
}

func (m *Metrics) StaleCheck(ctx context.Context, result string) {
	m.staleChecks.Add(ctx, 1, metric.WithAttributes(attribute.String(attrResult, result)))
}

func (m *Metrics) PositionRequest(ctx context.Context, result string, d time.Duration) {
	attrs := metric.WithAttributes(attribute.String(attrResult, result))
	m.positionRequests.Add(ctx, 1, attrs)
	m.requestDuration.Record(ctx, d.Seconds(), attrs)
}

func (m *Metrics) WorkerActive(ctx context.Context, delta int64) { m.workersActive.Add(ctx, delta) }

func (m *Metrics) RegisterQueueSize(size func() int) error {
	_, err := otel.Meter("trip-service").Int64ObservableGauge(
		"tripgo.position_requests.queue.size",
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			o.Observe(int64(size()))
			return nil
		}),
	)
	return err
}

func (m *Metrics) EventPublished(ctx context.Context, eventType, result string) {
	m.eventsPublished.Add(ctx, 1, metric.WithAttributes(
		attribute.String("event_type", eventType),
		attribute.String(attrResult, result),
	))
}

func (m *Metrics) PublishDuration(ctx context.Context, topic string, d time.Duration) {
	m.publishDuration.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String("messaging.destination.name", topic),
	))
}

func (m *Metrics) CommandConsumed(ctx context.Context, result string) {
	m.commandsConsumed.Add(ctx, 1, metric.WithAttributes(attribute.String(attrResult, result)))
}

func (m *Metrics) RegisterConsumerLag(lag func(ctx context.Context) (int64, error)) error {
	_, err := otel.Meter("trip-service").Int64ObservableGauge(
		"tripgo.consumer.lag",
		metric.WithDescription("Messages in the commands topic not yet read by the consumer group"),
		metric.WithInt64Callback(func(ctx context.Context, o metric.Int64Observer) error {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if v, err := lag(cctx); err == nil {
				m.lastLag.Store(v)
			}
			o.Observe(m.lastLag.Load())
			return nil
		}),
	)
	return err
}
