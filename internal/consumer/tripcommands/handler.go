package tripcommands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/infra/kafka"
	"github.com/Lebedeva2006/go-labs/internal/model"
	"github.com/Lebedeva2006/go-labs/internal/usecase/trip/createfromcommand"
)

const (
	ResultOK        = "ok"
	ResultDuplicate = "duplicate"
	ResultDLQ       = "dlq"

	reasonInvalidJSON      = "invalid_json"
	reasonValidationFailed = "validation_failed"
	reasonDriverBusy       = "driver_busy"
	reasonInternal         = "internal_error"
)

type (
	processor interface {
		Execute(ctx context.Context, commandID uuid.UUID, in model.CreateTripInput) (createfromcommand.Result, error)
	}
	dlqProducer interface {
		Publish(ctx context.Context, topic string, key []byte, headers []kafka.Header, value []byte) error
	}
	metrics interface {
		CommandConsumed(ctx context.Context, result string)
	}
)

type Handler struct {
	uc       processor
	dlq      dlqProducer
	dlqTopic string
	m        metrics
	log      *slog.Logger
	now      func() time.Time
}

func New(uc processor, dlq dlqProducer, dlqTopic string, m metrics, log *slog.Logger) *Handler {
	return &Handler{uc: uc, dlq: dlq, dlqTopic: dlqTopic, m: m, log: log, now: time.Now}
}

func (h *Handler) Handle(ctx context.Context, msg kafka.Message) error {
	commandID, in, err := parse(msg.Value)
	if err != nil {
		return h.sendToDLQ(ctx, msg, err)
	}

	res, err := h.uc.Execute(ctx, commandID, in)
	if err != nil {
		return h.sendToDLQ(ctx, msg, err)
	}

	if res.Duplicate {
		h.m.CommandConsumed(ctx, ResultDuplicate)
		h.log.InfoContext(ctx, "duplicate command skipped", "command_id", commandID.String())
		return nil
	}

	h.m.CommandConsumed(ctx, ResultOK)
	h.log.InfoContext(ctx, "trip created from command",
		"command_id", commandID.String(), "trip_id", res.Trip.ID.String())
	return nil
}

func (h *Handler) sendToDLQ(ctx context.Context, msg kafka.Message, cause error) error {
	reason := classify(cause)

	headers := make([]kafka.Header, 0, len(msg.Headers)+6)
	headers = append(headers, msg.Headers...)
	headers = append(headers,
		kafka.Header{Key: "dlq.reason", Value: []byte(reason)},
		kafka.Header{Key: "dlq.error", Value: []byte(cause.Error())},
		kafka.Header{Key: "dlq.original_topic", Value: []byte(msg.Topic)},
		kafka.Header{Key: "dlq.original_partition", Value: []byte(strconv.Itoa(int(msg.Partition)))},
		kafka.Header{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(msg.Offset, 10))},
		kafka.Header{Key: "dlq.occurred_at", Value: []byte(h.now().UTC().Format(time.RFC3339))},
	)

	if err := h.dlq.Publish(ctx, h.dlqTopic, msg.Key, headers, msg.Value); err != nil {
		h.log.ErrorContext(ctx, "failed to write message to DLQ",
			"topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "error", err)
		return fmt.Errorf("tripcommands: write to dlq: %w", err)
	}

	h.m.CommandConsumed(ctx, ResultDLQ)
	h.log.ErrorContext(ctx, "message sent to DLQ",
		"reason", reason, "error", cause,
		"topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset)
	return nil
}

func classify(err error) string {
	var ve *domain.ValidationError
	switch {
	case errors.Is(err, errInvalidJSON):
		return reasonInvalidJSON
	case errors.As(err, &ve):
		return reasonValidationFailed
	case errors.Is(err, domain.ErrDriverBusy):
		return reasonDriverBusy
	default:
		return reasonInternal
	}
}
