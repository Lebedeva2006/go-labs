package positions

import (
	"sync"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
)

type Result string

const (
	ResultQueued    Result = "queued"
	ResultDuplicate Result = "duplicate"
	ResultDropped   Result = "dropped"
)

type Queue struct {
	mu      sync.Mutex
	pending map[uuid.UUID]struct{}
	ch      chan domain.StaleTrip
}

func NewQueue(size int) *Queue {
	return &Queue{
		pending: make(map[uuid.UUID]struct{}, size),
		ch:      make(chan domain.StaleTrip, size),
	}
}

func (q *Queue) Enqueue(t domain.StaleTrip) Result {
	q.mu.Lock()
	defer q.mu.Unlock()

	if _, ok := q.pending[t.ID]; ok {
		return ResultDuplicate
	}
	select {
	case q.ch <- t:
		q.pending[t.ID] = struct{}{}
		return ResultQueued
	default:
		return ResultDropped
	}
}

func (q *Queue) Cancel(id uuid.UUID) {
	q.mu.Lock()
	delete(q.pending, id)
	q.mu.Unlock()
}

func (q *Queue) claim(id uuid.UUID) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	_, ok := q.pending[id]
	delete(q.pending, id)
	return ok
}

func (q *Queue) Len() int { return len(q.ch) }

func (q *Queue) Close() { close(q.ch) }
