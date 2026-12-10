package trip

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Lebedeva2006/go-labs/internal/infra/postgres/transaction"
)

type ProcessedCommandsRepository struct {
	pool         *pgxpool.Pool
	queryTimeout time.Duration
}

func NewProcessedCommandsRepository(pool *pgxpool.Pool, queryTimeout time.Duration) *ProcessedCommandsRepository {
	return &ProcessedCommandsRepository{pool: pool, queryTimeout: queryTimeout}
}

func (r *ProcessedCommandsRepository) Exists(ctx context.Context, commandID uuid.UUID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	exec := transaction.ExecutorFromContext(ctx, r.pool)

	var exists bool
	err := exec.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM processed_commands WHERE command_id = $1)`, commandID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("repository: failed to check processed command: %w", err)
	}
	return exists, nil
}

func (r *ProcessedCommandsRepository) Insert(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	exec := transaction.ExecutorFromContext(ctx, r.pool)

	tag, err := exec.Exec(ctx,
		`INSERT INTO processed_commands (command_id, trip_id) VALUES ($1, $2) ON CONFLICT (command_id) DO NOTHING`,
		commandID, tripID)
	if err != nil {
		return false, fmt.Errorf("repository: failed to insert processed command: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}
