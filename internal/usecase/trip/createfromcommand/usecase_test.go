package createfromcommand_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	domain "github.com/Lebedeva2006/go-labs/internal/domain/trip"
	"github.com/Lebedeva2006/go-labs/internal/model"
	"github.com/Lebedeva2006/go-labs/internal/usecase/trip/createfromcommand"
)

type fakeCreator struct {
	calls int
	err   error
}

func (f *fakeCreator) Execute(_ context.Context, in model.CreateTripInput) (domain.Trip, error) {
	f.calls++
	if f.err != nil {
		return domain.Trip{}, f.err
	}
	return domain.Trip{ID: uuid.New(), DriverID: in.DriverID, UserID: in.UserID, Status: domain.TripStatusActive}, nil
}

type fakeInbox struct {
	seen        map[uuid.UUID]bool
	insertTaken bool
}

func (f *fakeInbox) Exists(_ context.Context, id uuid.UUID) (bool, error) { return f.seen[id], nil }
func (f *fakeInbox) Insert(_ context.Context, id, _ uuid.UUID) (bool, error) {
	if f.insertTaken || f.seen[id] {
		return false, nil
	}
	f.seen[id] = true
	return true, nil
}

type fakeTx struct{ rolledBack bool }

func (f *fakeTx) Do(ctx context.Context, fn func(context.Context) error) error {
	err := fn(ctx)
	f.rolledBack = err != nil
	return err
}

func TestExecute_CreatesAndRemembersCommand(t *testing.T) {
	creator, inbox, tx := &fakeCreator{}, &fakeInbox{seen: map[uuid.UUID]bool{}}, &fakeTx{}
	uc := createfromcommand.New(creator, inbox, tx)
	cmd := uuid.New()

	res, err := uc.Execute(context.Background(), cmd, model.CreateTripInput{DriverID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if res.Duplicate || res.Trip.ID == uuid.Nil {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !inbox.seen[cmd] || tx.rolledBack {
		t.Fatal("command must be stored and the transaction committed")
	}
}

func TestExecute_RepeatedCommandCreatesNoSecondTrip(t *testing.T) {
	creator, inbox, tx := &fakeCreator{}, &fakeInbox{seen: map[uuid.UUID]bool{}}, &fakeTx{}
	uc := createfromcommand.New(creator, inbox, tx)
	cmd := uuid.New()
	in := model.CreateTripInput{DriverID: uuid.New()}

	if _, err := uc.Execute(context.Background(), cmd, in); err != nil {
		t.Fatal(err)
	}
	res, err := uc.Execute(context.Background(), cmd, in)
	if err != nil {
		t.Fatalf("duplicate must not be an error, got %v", err)
	}
	if !res.Duplicate {
		t.Fatal("second delivery must be reported as duplicate")
	}
	if creator.calls != 1 {
		t.Fatalf("trip created %d times, want 1", creator.calls)
	}
}

func TestExecute_RaceOnInsertRollsBack(t *testing.T) {
	creator, inbox, tx := &fakeCreator{}, &fakeInbox{seen: map[uuid.UUID]bool{}, insertTaken: true}, &fakeTx{}
	uc := createfromcommand.New(creator, inbox, tx)

	res, err := uc.Execute(context.Background(), uuid.New(), model.CreateTripInput{})
	if err != nil || !res.Duplicate {
		t.Fatalf("want duplicate without error, got %+v, %v", res, err)
	}
	if !tx.rolledBack {
		t.Fatal("transaction must be rolled back so the extra trip disappears")
	}
}

func TestExecute_DriverBusyIsAConflictNotADuplicate(t *testing.T) {
	creator := &fakeCreator{err: domain.ErrDriverBusy}
	inbox, tx := &fakeInbox{seen: map[uuid.UUID]bool{}}, &fakeTx{}
	uc := createfromcommand.New(creator, inbox, tx)
	cmd := uuid.New()

	_, err := uc.Execute(context.Background(), cmd, model.CreateTripInput{})
	if !errors.Is(err, domain.ErrDriverBusy) {
		t.Fatalf("want ErrDriverBusy, got %v", err)
	}
	if inbox.seen[cmd] {
		t.Fatal("a failed command must not be remembered")
	}
}
