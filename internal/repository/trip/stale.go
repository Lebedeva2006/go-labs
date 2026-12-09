package trip

import (
	"context"
	"fmt"
	"time"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/infra/postgres/transaction"
)

func (r *TripRepository) ListStale(ctx context.Context, staleAfter time.Duration) ([]domain.StaleTrip, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	exec := transaction.ExecutorFromContext(ctx, r.pool)

	const query = `
SELECT id, driver_id
FROM trips
WHERE status = 'active'
  AND COALESCE(last_position_at, started_at) < now() - make_interval(secs => $1)
ORDER BY COALESCE(last_position_at, started_at) ASC`

	rows, err := exec.Query(ctx, query, staleAfter.Seconds())
	if err != nil {
		return nil, fmt.Errorf("repository: failed to query stale trips: %w", err)
	}
	defer rows.Close()

	trips := make([]domain.StaleTrip, 0)
	for rows.Next() {
		var s domain.StaleTrip
		if err := rows.Scan(&s.ID, &s.DriverID); err != nil {
			return nil, fmt.Errorf("repository: failed to scan stale trip: %w", err)
		}
		trips = append(trips, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repository: failed to iterate stale trips: %w", err)
	}
	return trips, nil
}
