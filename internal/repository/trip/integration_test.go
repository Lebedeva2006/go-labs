//go:build integration

package trip_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/infra/postgres/transaction"
	repository "github.com/Lebedeva2006/go-labs/internal/repository/trip"
)

func setup(t *testing.T) (*pgxpool.Pool, *repository.TripRepository, *repository.TripStatusHistoryRepository, transaction.TxManager) {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool,
		repository.NewTripRepository(pool, 5*time.Second),
		repository.NewTripStatusHistoryRepository(pool, 5*time.Second),
		transaction.NewTxManager(pool)
}

func newTrip() domain.Trip {
	return domain.Trip{
		ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(),
		StartPoint: domain.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   domain.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      100, Status: domain.TripStatusActive, StartedAt: time.Now().UTC(),
	}
}

func cleanup(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM trips WHERE id = $1`, id)
	})
}

func TestCreateAndGet(t *testing.T) {
	pool, trips, _, _ := setup(t)
	tr := newTrip()
	cleanup(t, pool, tr.ID)

	if err := trips.Create(context.Background(), tr); err != nil {
		t.Fatal(err)
	}
	got, err := trips.GetByID(context.Background(), tr.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != tr.ID || got.Price != tr.Price || got.Status != domain.TripStatusActive {
		t.Fatalf("unexpected trip: %+v", got)
	}
}

func TestGetNotFound(t *testing.T) {
	_, trips, _, _ := setup(t)
	_, err := trips.GetByID(context.Background(), uuid.NewString())
	if !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatalf("got %v, want ErrTripNotFound", err)
	}
}

func TestDriverBusy(t *testing.T) {
	pool, trips, _, _ := setup(t)
	first := newTrip()
	second := newTrip()
	second.DriverID = first.DriverID
	cleanup(t, pool, first.ID)
	cleanup(t, pool, second.ID)

	if err := trips.Create(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	if err := trips.Create(context.Background(), second); !errors.Is(err, domain.ErrDriverBusy) {
		t.Fatalf("got %v, want ErrDriverBusy", err)
	}
}

func TestFinish(t *testing.T) {
	pool, trips, _, _ := setup(t)
	tr := newTrip()
	cleanup(t, pool, tr.ID)
	ctx := context.Background()

	if err := trips.Create(ctx, tr); err != nil {
		t.Fatal(err)
	}
	if err := trips.Finish(ctx, tr.ID.String(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := trips.Finish(ctx, tr.ID.String(), time.Now().UTC()); !errors.Is(err, domain.ErrTripCompleted) {
		t.Fatalf("got %v, want ErrTripCompleted", err)
	}
	if err := trips.Finish(ctx, uuid.NewString(), time.Now().UTC()); !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatalf("got %v, want ErrTripNotFound", err)
	}
}

func TestTransactionRollback(t *testing.T) {
	pool, trips, history, tx := setup(t)
	tr := newTrip()
	cleanup(t, pool, tr.ID)
	boom := errors.New("boom")

	err := tx.Do(context.Background(), func(ctx context.Context) error {
		if err := trips.Create(ctx, tr); err != nil {
			return err
		}
		if err := history.Create(ctx, tr.ID.String(), nil, domain.TripStatusActive, "created"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v, want boom", err)
	}

	var trCount, histCount int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM trips WHERE id=$1`, tr.ID).Scan(&trCount)
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM trip_status_history WHERE trip_id=$1`, tr.ID).Scan(&histCount)
	if trCount != 0 || histCount != 0 {
		t.Fatalf("rollback failed: trips=%d history=%d", trCount, histCount)
	}
}

func createTrip(t *testing.T, pool *pgxpool.Pool, trips *repository.TripRepository) domain.Trip {
	t.Helper()
	tr := newTrip()
	cleanup(t, pool, tr.ID)
	if err := trips.Create(context.Background(), tr); err != nil {
		t.Fatal(err)
	}
	return tr
}

func nowMicro() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

func TestAddAndListPositions(t *testing.T) {
	pool, trips, _, _ := setup(t)
	tr := createTrip(t, pool, trips)
	ctx := context.Background()

	p, err := trips.AddPosition(ctx, domain.Position{
		TripID:     tr.ID,
		Coords:     domain.Coordinates{Latitude: 59.9, Longitude: 30.3},
		RecordedAt: nowMicro(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == 0 {
		t.Fatal("expected generated id")
	}

	list, err := trips.ListPositions(ctx, tr.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != p.ID || list[0].TripID != tr.ID {
		t.Fatalf("unexpected list: %+v", list)
	}
}

func TestListPositions_EmptyAndOrder(t *testing.T) {
	pool, trips, _, _ := setup(t)
	tr := createTrip(t, pool, trips)
	ctx := context.Background()

	empty, err := trips.ListPositions(ctx, tr.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("want empty non-nil slice, got %#v", empty)
	}

	base := nowMicro()
	times := []time.Time{base.Add(2 * time.Second), base, base}
	ids := make([]int64, 0, len(times))
	for _, at := range times {
		p, err := trips.AddPosition(ctx, domain.Position{
			TripID: tr.ID, Coords: domain.Coordinates{Latitude: 1, Longitude: 1}, RecordedAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}

	list, err := trips.ListPositions(ctx, tr.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{ids[1], ids[2], ids[0]}
	for i, p := range list {
		if p.ID != want[i] {
			t.Fatalf("position %d: id=%d, want %d (list=%+v)", i, p.ID, want[i], list)
		}
	}
}

func TestTouchLastPosition_NeverMovesBack(t *testing.T) {
	pool, trips, _, _ := setup(t)
	tr := createTrip(t, pool, trips)
	ctx := context.Background()

	middle := nowMicro()
	older := middle.Add(-time.Hour)
	newer := middle.Add(time.Hour)

	check := func(want time.Time) {
		t.Helper()
		got, err := trips.GetByID(ctx, tr.ID.String())
		if err != nil {
			t.Fatal(err)
		}
		if got.LastPositionAt == nil || !got.LastPositionAt.Equal(want) {
			t.Fatalf("last_position_at = %v, want %v", got.LastPositionAt, want)
		}
	}

	steps := []struct {
		at   time.Time
		want time.Time
	}{
		{middle, middle},
		{newer, newer},
		{older, newer},
	}
	for _, s := range steps {
		if err := trips.TouchLastPosition(ctx, tr.ID.String(), s.at); err != nil {
			t.Fatal(err)
		}
		check(s.want)
	}
}

func TestPositionTransactionRollback(t *testing.T) {
	pool, trips, _, tx := setup(t)
	tr := createTrip(t, pool, trips)
	boom := errors.New("boom")
	at := nowMicro()

	err := tx.Do(context.Background(), func(ctx context.Context) error {
		if _, err := trips.AddPosition(ctx, domain.Position{
			TripID: tr.ID, Coords: domain.Coordinates{Latitude: 1, Longitude: 1}, RecordedAt: at,
		}); err != nil {
			return err
		}
		if err := trips.TouchLastPosition(ctx, tr.ID.String(), at); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v, want boom", err)
	}

	list, err := trips.ListPositions(context.Background(), tr.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("position was not rolled back: %+v", list)
	}
	got, err := trips.GetByID(context.Background(), tr.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if got.LastPositionAt != nil {
		t.Fatalf("last_position_at was not rolled back: %v", got.LastPositionAt)
	}
}

const staleAfter = time.Minute

func ageTrip(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, startedAgo time.Duration) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`UPDATE trips SET started_at = now() - make_interval(secs => $2) WHERE id = $1`,
		id, startedAgo.Seconds())
	if err != nil {
		t.Fatal(err)
	}
}

func TestListStale(t *testing.T) {
	pool, trips, _, _ := setup(t)
	ctx := context.Background()

	noCoords := createTrip(t, pool, trips)
	ageTrip(t, pool, noCoords.ID, time.Hour)

	fresh := createTrip(t, pool, trips)
	_ = fresh

	staleButFreshPos := createTrip(t, pool, trips)
	ageTrip(t, pool, staleButFreshPos.ID, time.Hour)
	if err := trips.TouchLastPosition(ctx, staleButFreshPos.ID.String(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	completed := createTrip(t, pool, trips)
	ageTrip(t, pool, completed.ID, time.Hour)
	if err := trips.Finish(ctx, completed.ID.String(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	got, err := trips.ListStale(ctx, staleAfter)
	if err != nil {
		t.Fatal(err)
	}
	found := map[uuid.UUID]bool{}
	for _, s := range got {
		found[s.ID] = true
	}
	if !found[noCoords.ID] {
		t.Error("trip without positions must be selected")
	}
	for name, id := range map[string]uuid.UUID{
		"fresh": fresh.ID, "recent position": staleButFreshPos.ID, "completed": completed.ID,
	} {
		if found[id] {
			t.Errorf("%s trip must not be selected", name)
		}
	}
}

func TestListStale_OldestFirst(t *testing.T) {
	pool, trips, _, _ := setup(t)
	older := createTrip(t, pool, trips)
	newer := createTrip(t, pool, trips)
	ageTrip(t, pool, older.ID, 3*time.Hour)
	ageTrip(t, pool, newer.ID, 2*time.Hour)

	got, err := trips.ListStale(context.Background(), staleAfter)
	if err != nil {
		t.Fatal(err)
	}
	posOlder, posNewer := -1, -1
	for i, s := range got {
		switch s.ID {
		case older.ID:
			posOlder = i
		case newer.ID:
			posNewer = i
		}
	}
	if posOlder < 0 || posNewer < 0 || posOlder > posNewer {
		t.Fatalf("older must come first: older=%d newer=%d", posOlder, posNewer)
	}
}
