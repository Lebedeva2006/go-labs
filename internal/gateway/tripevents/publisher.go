package tripevents

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/infra/kafka"
)

const (
	EventTypeTripCompleted = "trip.completed"

	resultOK    = "ok"
	resultError = "error"

	publishTimeout = 3 * time.Second
)

type producer interface {
	Publish(ctx context.Context, topic string, key []byte, headers []kafka.Header, value []byte) error
}

type metrics interface {
	EventPublished(ctx context.Context, eventType, result string)
}

type TripCompletedEvent struct {
	EventID    uuid.UUID `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     uuid.UUID `json:"trip_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

type Publisher struct {
	p     producer
	topic string
	m     metrics
	now   func() time.Time
	newID func() uuid.UUID
}

func New(p producer, topic string, m metrics) *Publisher {
	return &Publisher{p: p, topic: topic, m: m, now: time.Now, newID: uuid.New}
}

func (p *Publisher) PublishTripCompleted(ctx context.Context, t domain.Trip) error {
	now := p.now().UTC()
	finished := now
	if t.FinishedAt != nil {
		finished = t.FinishedAt.UTC()
	}

	ev := TripCompletedEvent{
		EventID: p.newID(), EventType: EventTypeTripCompleted,
		TripID: t.ID, UserID: t.UserID, DriverID: t.DriverID,
		Price:     t.Price,
		StartedAt: t.StartedAt.UTC(), FinishedAt: finished, OccurredAt: now,
	}
	body, err := json.Marshal(ev)
	if err != nil {
		p.m.EventPublished(ctx, EventTypeTripCompleted, resultError)
		return fmt.Errorf("tripevents: marshal event: %w", err)
	}

	headers := []kafka.Header{
		{Key: "event_type", Value: []byte(EventTypeTripCompleted)},
		{Key: "event_id", Value: []byte(ev.EventID.String())},
		{Key: "content-type", Value: []byte("application/json")},
	}

	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()

	if err := p.p.Publish(pctx, p.topic, []byte(t.ID.String()), headers, body); err != nil {
		p.m.EventPublished(ctx, EventTypeTripCompleted, resultError)
		return err
	}
	p.m.EventPublished(ctx, EventTypeTripCompleted, resultOK)
	return nil
}
