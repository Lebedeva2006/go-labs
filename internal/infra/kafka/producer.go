package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type producerMetrics interface {
	PublishDuration(ctx context.Context, topic string, d time.Duration)
}

type Producer struct {
	cl     *kgo.Client
	m      producerMetrics
	tracer trace.Tracer
}

func NewProducer(brokers []string, m producerMetrics) (*Producer, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.RecordDeliveryTimeout(5*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("kafka: create producer: %w", err)
	}
	return &Producer{cl: cl, m: m, tracer: otel.Tracer("trip-service/kafka")}, nil
}

func (p *Producer) Publish(ctx context.Context, topic string, key []byte, headers []Header, value []byte) error {
	ctx, span := p.tracer.Start(ctx, "publish "+topic,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", topic),
			attribute.String("messaging.operation.type", "publish"),
		))
	defer span.End()

	hs := append([]Header(nil), headers...)
	otel.GetTextMapPropagator().Inject(ctx, headerCarrier{&hs})

	rec := &kgo.Record{Topic: topic, Key: key, Value: value}
	for _, h := range hs {
		rec.Headers = append(rec.Headers, kgo.RecordHeader{Key: h.Key, Value: h.Value})
	}

	start := time.Now()
	err := p.cl.ProduceSync(ctx, rec).FirstErr()
	p.m.PublishDuration(ctx, topic, time.Since(start))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "publish failed")
		return fmt.Errorf("kafka: publish to %s: %w", topic, err)
	}
	return nil
}

func (p *Producer) Close(ctx context.Context) {
	_ = p.cl.Flush(ctx)
	p.cl.Close()
}
