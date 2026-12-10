package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	processTimeout = 30 * time.Second
	commitTimeout  = 10 * time.Second
	retryPause     = time.Second
	partitionQueue = 5
)

type HandlerFunc func(ctx context.Context, msg Message) error

type ConsumerConfig struct {
	Brokers     []string
	Group       string
	Topic       string
	Concurrency int
	FromEnd     bool
}

type topicPartition struct {
	topic     string //nolint:unused // используется как ключ в map[topicPartition]
	partition int32  //nolint:unused // используется как ключ в map[topicPartition]
}

type Consumer struct {
	cl     *kgo.Client
	adm    *kadm.Client
	cfg    ConsumerConfig
	handle HandlerFunc
	log    *slog.Logger
	tracer trace.Tracer
	sem    chan struct{}

	mu        sync.Mutex
	workers   map[topicPartition]*partitionWorker
	runCtx    context.Context
	readyOnce sync.Once
	ready     chan struct{}
}

func NewConsumer(cfg ConsumerConfig, h HandlerFunc, log *slog.Logger) (*Consumer, error) {
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 1
	}
	c := &Consumer{
		cfg:     cfg,
		handle:  h,
		log:     log,
		tracer:  otel.Tracer("trip-service/kafka"),
		sem:     make(chan struct{}, cfg.Concurrency),
		workers: make(map[topicPartition]*partitionWorker),
		runCtx:  context.Background(),
		ready:   make(chan struct{}),
	}

	reset := kgo.NewOffset().AtStart()
	if cfg.FromEnd {
		reset = kgo.NewOffset().AtEnd()
	}
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumerGroup(cfg.Group),
		kgo.ConsumeTopics(cfg.Topic),
		kgo.ConsumeResetOffset(reset),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.OnPartitionsAssigned(c.assigned),
		kgo.OnPartitionsRevoked(c.lost),
		kgo.OnPartitionsLost(c.lost),
	)
	if err != nil {
		return nil, fmt.Errorf("kafka: create consumer: %w", err)
	}
	c.cl = cl
	c.adm = kadm.NewClient(cl)
	return c, nil
}

func (c *Consumer) Ready() <-chan struct{} { return c.ready }

func (c *Consumer) Run(ctx context.Context) {
	c.mu.Lock()
	c.runCtx = ctx
	c.mu.Unlock()

	for {
		fetches := c.cl.PollRecords(ctx, 100)
		if fetches.IsClientClosed() {
			break
		}
		fetches.EachError(func(topic string, p int32, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			c.log.Error("kafka fetch error", "topic", topic, "partition", p, "error", err)
		})
		fetches.EachPartition(func(p kgo.FetchTopicPartition) {
			if len(p.Records) == 0 {
				return
			}
			c.mu.Lock()
			w := c.workers[topicPartition{p.Topic, p.Partition}]
			c.mu.Unlock()
			if w == nil {
				return
			}
			select {
			case w.recs <- p.Records:
			case <-w.quit:
			case <-ctx.Done():
			}
		})
		c.cl.AllowRebalance()
		if ctx.Err() != nil {
			break
		}
	}
	c.stopWorkers(c.allWorkers())
}

func (c *Consumer) Close() { c.cl.Close() }

func (c *Consumer) Lag(ctx context.Context) (int64, error) {
	lags, err := c.adm.Lag(ctx, c.cfg.Group)
	if err != nil {
		return 0, fmt.Errorf("kafka: describe lag: %w", err)
	}
	gl, ok := lags[c.cfg.Group]
	if !ok {
		return 0, fmt.Errorf("kafka: group %s not found", c.cfg.Group)
	}
	if err := gl.Error(); err != nil {
		return 0, fmt.Errorf("kafka: group lag: %w", err)
	}
	return gl.Lag.Total(), nil
}

type partitionWorker struct {
	c        *Consumer
	tp       topicPartition
	recs     chan []*kgo.Record
	quit     chan struct{}
	done     chan struct{}
	quitOnce sync.Once
	runCtx   context.Context
}

func (w *partitionWorker) stop() { w.quitOnce.Do(func() { close(w.quit) }) }

func (c *Consumer) assigned(_ context.Context, _ *kgo.Client, assigned map[string][]int32) {
	c.mu.Lock()
	runCtx := c.runCtx
	for topic, parts := range assigned {
		for _, p := range parts {
			w := &partitionWorker{
				c:      c,
				tp:     topicPartition{topic, p},
				recs:   make(chan []*kgo.Record, partitionQueue),
				quit:   make(chan struct{}),
				done:   make(chan struct{}),
				runCtx: runCtx,
			}
			c.workers[w.tp] = w
			go w.run()
		}
	}
	c.mu.Unlock()
	c.readyOnce.Do(func() { close(c.ready) })
}

func (c *Consumer) lost(_ context.Context, _ *kgo.Client, lost map[string][]int32) {
	var ws []*partitionWorker
	c.mu.Lock()
	for topic, parts := range lost {
		for _, p := range parts {
			tp := topicPartition{topic, p}
			if w := c.workers[tp]; w != nil {
				ws = append(ws, w)
				delete(c.workers, tp)
			}
		}
	}
	c.mu.Unlock()
	c.stopWorkers(ws)
}

func (c *Consumer) allWorkers() []*partitionWorker {
	c.mu.Lock()
	defer c.mu.Unlock()
	ws := make([]*partitionWorker, 0, len(c.workers))
	for tp, w := range c.workers {
		ws = append(ws, w)
		delete(c.workers, tp)
	}
	return ws
}

func (c *Consumer) stopWorkers(ws []*partitionWorker) {
	for _, w := range ws {
		w.stop()
	}
	for _, w := range ws {
		<-w.done
	}
}

func (w *partitionWorker) stopped() bool {
	select {
	case <-w.quit:
		return true
	case <-w.runCtx.Done():
		return true
	default:
		return false
	}
}

func (w *partitionWorker) run() {
	defer close(w.done)
	for {
		select {
		case <-w.quit:
			return
		case <-w.runCtx.Done():
			return
		case recs := <-w.recs:
			for _, rec := range recs {
				if w.stopped() || !w.process(rec) {
					return
				}
			}
		}
	}
}

func (w *partitionWorker) process(rec *kgo.Record) bool {
	c := w.c

	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-w.quit:
		return false
	case <-w.runCtx.Done():
		return false
	}

	msg := toMessage(rec)
	for {
		err := c.handleOne(w.runCtx, msg)
		if err == nil {
			break
		}
		c.log.Error("message handler failed, will retry",
			"topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "error", err)
		select {
		case <-time.After(retryPause):
		case <-w.quit:
			return false
		case <-w.runCtx.Done():
			return false
		}
	}

	cctx, cancel := context.WithTimeout(context.Background(), commitTimeout)
	defer cancel()
	if err := c.cl.CommitRecords(cctx, rec); err != nil {
		c.log.Error("offset commit failed; message may be redelivered",
			"topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "error", err)
	}
	return true
}

func (c *Consumer) handleOne(runCtx context.Context, msg Message) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(runCtx), processTimeout)
	defer cancel()

	hs := msg.Headers
	ctx = otel.GetTextMapPropagator().Extract(ctx, headerCarrier{&hs})
	ctx, span := c.tracer.Start(ctx, "process "+msg.Topic,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", msg.Topic),
			attribute.String("messaging.operation.type", "process"),
			attribute.String("messaging.destination.partition.id", strconv.Itoa(int(msg.Partition))),
			attribute.Int64("messaging.kafka.offset", msg.Offset),
			attribute.String("messaging.consumer.group.name", c.cfg.Group),
		))
	defer span.End()

	err := c.handle(ctx, msg)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "handler failed")
	}
	return err
}

func toMessage(rec *kgo.Record) Message {
	hs := make([]Header, 0, len(rec.Headers))
	for _, h := range rec.Headers {
		hs = append(hs, Header{Key: h.Key, Value: h.Value})
	}
	return Message{
		Topic: rec.Topic, Partition: rec.Partition, Offset: rec.Offset,
		Key: rec.Key, Value: rec.Value, Headers: hs, Timestamp: rec.Timestamp,
	}
}
