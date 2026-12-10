package container

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Lebedeva2006/go-labs/internal/config"
	"github.com/Lebedeva2006/go-labs/internal/consumer/tripcommands"
	"github.com/Lebedeva2006/go-labs/internal/gateway/push"
	"github.com/Lebedeva2006/go-labs/internal/gateway/tripevents"
	api "github.com/Lebedeva2006/go-labs/internal/generated"
	grpcserver "github.com/Lebedeva2006/go-labs/internal/grpc/server"
	grpctrip "github.com/Lebedeva2006/go-labs/internal/grpc/trip"
	grpcaddpositionh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/addposition"
	grpccreateh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/create"
	grpcfinishh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/finish"
	grpcgeth "github.com/Lebedeva2006/go-labs/internal/grpc/trip/get"
	grpclistpositionsh "github.com/Lebedeva2006/go-labs/internal/grpc/trip/listpositions"
	"github.com/Lebedeva2006/go-labs/internal/http/middleware"
	"github.com/Lebedeva2006/go-labs/internal/http/response"
	"github.com/Lebedeva2006/go-labs/internal/http/server"
	addpositionh "github.com/Lebedeva2006/go-labs/internal/http/trip/addposition"
	createh "github.com/Lebedeva2006/go-labs/internal/http/trip/create"
	finishh "github.com/Lebedeva2006/go-labs/internal/http/trip/finish"
	geth "github.com/Lebedeva2006/go-labs/internal/http/trip/get"
	listpositionsh "github.com/Lebedeva2006/go-labs/internal/http/trip/listpositions"
	"github.com/Lebedeva2006/go-labs/internal/infra/kafka"
	"github.com/Lebedeva2006/go-labs/internal/infra/postgres"
	"github.com/Lebedeva2006/go-labs/internal/infra/postgres/transaction"
	"github.com/Lebedeva2006/go-labs/internal/infra/telemetry"
	repository "github.com/Lebedeva2006/go-labs/internal/repository/trip"
	addpositionuc "github.com/Lebedeva2006/go-labs/internal/usecase/trip/addposition"
	createuc "github.com/Lebedeva2006/go-labs/internal/usecase/trip/create"
	createfromcommanduc "github.com/Lebedeva2006/go-labs/internal/usecase/trip/createfromcommand"
	finishuc "github.com/Lebedeva2006/go-labs/internal/usecase/trip/finish"
	getuc "github.com/Lebedeva2006/go-labs/internal/usecase/trip/get"
	listpositionsuc "github.com/Lebedeva2006/go-labs/internal/usecase/trip/listpositions"
	"github.com/Lebedeva2006/go-labs/internal/worker/positions"
)

type Container struct {
	Handler http.Handler
	Log     *slog.Logger

	scanner      *positions.Scanner
	queue        *positions.Queue
	pool         *positions.Pool
	shutdown     func(ctx context.Context)
	GRPC         *grpcserver.Server
	consumer     *kafka.Consumer
	consumerDone chan struct{}
}

type positionRequester interface {
	RequestPosition(ctx context.Context, tripID, driverID uuid.UUID) error
}

func (c *Container) Start(ctx context.Context) {
	c.pool.Start()
	c.scanner.Start(ctx)
	go func() {
		defer close(c.consumerDone)
		c.consumer.Run(ctx)
	}()
}

func (c *Container) Shutdown(ctx context.Context) {
	c.scanner.Stop()
	c.queue.Close()
	if err := c.pool.Wait(ctx); err != nil {
		c.Log.Error("workers did not finish in time", "error", err)
	}
	select {
	case <-c.consumerDone:
	case <-ctx.Done():
		c.Log.Error("consumer did not stop in time")
	}
	c.shutdown(ctx)
}

func New(ctx context.Context, cfg config.Config) (*Container, error) {
	log := telemetry.NewLogger(cfg.LogLevel)

	shutdownTelemetry, err := telemetry.Setup(ctx)
	if err != nil {
		return nil, err
	}

	metrics, err := telemetry.NewMetrics()
	if err != nil {
		return nil, err
	}

	pgPool, err := postgres.NewPool(ctx, cfg)
	if err != nil {
		return nil, err
	}

	tx := transaction.NewTxManager(pgPool)
	trips := repository.NewTripRepository(pgPool, cfg.DatabaseQueryTimeout)
	history := repository.NewTripStatusHistoryRepository(pgPool, cfg.DatabaseQueryTimeout)

	producer, err := kafka.NewProducer(cfg.BrokerBrokers, metrics)
	if err != nil {
		pgPool.Close()
		_ = shutdownTelemetry(ctx)
		return nil, err
	}
	events := tripevents.New(producer, cfg.TripEventsTopic, metrics)
	queue := positions.NewQueue(cfg.PositionQueueSize)
	pusher, closePusher, err := newPusher(cfg, log)
	if err != nil {
		producer.Close(ctx)
		pgPool.Close()
		_ = shutdownTelemetry(ctx)
		return nil, err
	}
	workers := positions.NewPool(queue, pusher, cfg.PositionWorkers, cfg.PushRequestTimeout, log, metrics)
	scanner := positions.NewScanner(trips, queue, positions.NewTicker(cfg.PositionCheckInterval), cfg.PositionStaleAfter, log, metrics)
	if err := metrics.RegisterQueueSize(queue.Len); err != nil {
		closePusher()
		producer.Close(ctx)
		pgPool.Close()
		return nil, err
	}

	createUC := createuc.New(trips, history, tx, metrics, log)
	getUC := getuc.New(trips)
	finishUC := finishuc.New(trips, history, tx, metrics, log, finishuc.WithPublisher(events))
	addPositionUC := addpositionuc.New(trips, tx, metrics, queue)
	listPositionsUC := listpositionsuc.New(trips)

	inbox := repository.NewProcessedCommandsRepository(pgPool, cfg.DatabaseQueryTimeout)
	commandUC := createfromcommanduc.New(createUC, inbox, tx)
	commands := tripcommands.New(commandUC, producer, cfg.TripCommandsDLQTopic, metrics, log)
	consumer, err := kafka.NewConsumer(kafka.ConsumerConfig{
		Brokers:     cfg.BrokerBrokers,
		Group:       cfg.ConsumerGroup,
		Topic:       cfg.TripCommandsTopic,
		Concurrency: cfg.ConsumerConcurrency,
	}, commands.Handle, log)
	if err != nil {
		producer.Close(ctx)
		closePusher()
		pgPool.Close()
		_ = shutdownTelemetry(ctx)
		return nil, err
	}
	if err := metrics.RegisterConsumerLag(consumer.Lag); err != nil {
		consumer.Close()
		producer.Close(ctx)
		closePusher()
		pgPool.Close()
		_ = shutdownTelemetry(ctx)
		return nil, err
	}

	srv := &server.Server{
		Create:        createh.New(createUC, log),
		Get:           geth.New(getUC, log),
		Finish:        finishh.New(finishUC, log),
		AddPosition:   addpositionh.New(addPositionUC, log),
		ListPositions: listpositionsh.New(listPositionsUC, log),
		Pool:          postgres.PoolPinger{Pool: pgPool},
		QueryTimeout:  cfg.DatabaseQueryTimeout,
		Log:           log,
	}

	router := chi.NewRouter()
	router.Use(middleware.Recover(log), middleware.Tracing, middleware.Logging(log))

	mw, err := middleware.Metrics()
	if err != nil {
		closePusher()
		producer.Close(ctx)
		pgPool.Close()
		return nil, err
	}

	handler := api.HandlerWithOptions(srv, api.ChiServerOptions{
		BaseRouter:  router,
		Middlewares: []api.MiddlewareFunc{mw},
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			log.WarnContext(r.Context(), "invalid request parameter", "error", err)
			response.BadRequest(w, r, "invalid request parameter")
		},
	})

	grpcSrv, err := grpcserver.New(log, grpctrip.New(
		grpccreateh.New(createUC, log),
		grpcgeth.New(getUC, log),
		grpcfinishh.New(finishUC, log),
		grpcaddpositionh.New(addPositionUC, log),
		grpclistpositionsh.New(listPositionsUC, log),
	))
	if err != nil {
		closePusher()
		producer.Close(ctx)
		pgPool.Close()
		_ = shutdownTelemetry(ctx)
		return nil, err
	}

	return &Container{
		Handler:      handler,
		Log:          log,
		scanner:      scanner,
		queue:        queue,
		pool:         workers,
		GRPC:         grpcSrv,
		consumer:     consumer,
		consumerDone: make(chan struct{}),
		shutdown: func(ctx context.Context) {
			consumer.Close()
			producer.Close(ctx)
			closePusher()
			pgPool.Close()
			_ = shutdownTelemetry(ctx)
		},
	}, nil
}

func newPusher(cfg config.Config, log *slog.Logger) (positionRequester, func(), error) {
	switch cfg.PushTransport {
	case config.PushTransportHTTP:
		return push.New(cfg.PushHTTPURL, cfg.PushRequestTimeout), func() {}, nil
	case config.PushTransportGRPC:
		client, err := push.NewGRPC(cfg.PushGRPCAddr, cfg.PushRequestTimeout, log)
		if err != nil {
			return nil, nil, err
		}
		return client, func() { _ = client.Close() }, nil
	default:
		return nil, nil, fmt.Errorf("container: unknown push transport %q", cfg.PushTransport)
	}
}
