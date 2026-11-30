package trip

import (
	"context"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/infra/postgres/transaction"
)

func (r *TripRepository) AddPosition(ctx context.Context, p domain.Position) (domain.Position, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	exec := transaction.ExecutorFromContext(ctx, r.pool)

	query, args, err := sq.
		Insert("trip_positions").
		Columns("trip_id", "latitude", "longitude", "recorded_at").
		Values(p.TripID, p.Coords.Latitude, p.Coords.Longitude, p.RecordedAt).
		Suffix("RETURNING id").
		PlaceholderFormat(sq.Dollar).
		ToSql()
	if err != nil {
		return domain.Position{}, fmt.Errorf("repository: failed to build insert position query: %w", err)
	}

	if err := exec.QueryRow(ctx, query, args...).Scan(&p.ID); err != nil {
		return domain.Position{}, fmt.Errorf("repository: failed to insert position: %w", err)
	}

	return p, nil
}

func (r *TripRepository) TouchLastPosition(ctx context.Context, tripID string, recordedAt time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	exec := transaction.ExecutorFromContext(ctx, r.pool)

	query, args, err := sq.
		Update("trips").
		Set("last_position_at", recordedAt).
		Set("updated_at", sq.Expr("now()")).
		Where(sq.Eq{"id": tripID}).
		Where(sq.Or{
			sq.Expr("last_position_at IS NULL"),
			sq.Lt{"last_position_at": recordedAt},
		}).
		PlaceholderFormat(sq.Dollar).
		ToSql()
	if err != nil {
		return fmt.Errorf("repository: failed to build touch query: %w", err)
	}

	// RowsAffected == 0 не ошибка: координата старее текущей отметки.
	if _, err := exec.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("repository: failed to update last_position_at: %w", err)
	}

	return nil
}

func (r *TripRepository) ListPositions(ctx context.Context, tripID string) ([]domain.Position, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	exec := transaction.ExecutorFromContext(ctx, r.pool)

	query, args, err := sq.
		Select("id", "trip_id", "latitude", "longitude", "recorded_at").
		From("trip_positions").
		Where(sq.Eq{"trip_id": tripID}).
		OrderBy("recorded_at ASC", "id ASC").
		PlaceholderFormat(sq.Dollar).
		ToSql()
	if err != nil {
		return nil, fmt.Errorf("repository: failed to build list positions query: %w", err)
	}

	rows, err := exec.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("repository: failed to query positions: %w", err)
	}
	defer rows.Close()

	positions := make([]domain.Position, 0)
	for rows.Next() {
		var p domain.Position
		if err := rows.Scan(&p.ID, &p.TripID, &p.Coords.Latitude, &p.Coords.Longitude, &p.RecordedAt); err != nil {
			return nil, fmt.Errorf("repository: failed to scan position: %w", err)
		}
		positions = append(positions, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repository: failed to iterate positions: %w", err)
	}

	return positions, nil
}
