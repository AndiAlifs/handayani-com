package database

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func pplSqliteDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	prev := DB
	DB = db
	t.Cleanup(func() { DB = prev })
}

// Off Postgres there is no other pod to coordinate with: the workers start
// at once, synchronously.
func TestStartWorkersOffPostgresStartsAtOnce(t *testing.T) {
	pplSqliteDB(t)
	started := false
	StartWorkers(context.Background(), func(context.Context) <-chan struct{} { started = true; return nil })
	if !started {
		t.Fatal("workers did not start")
	}
}

// Setup runs the seeders after the schema, and their error is Setup's.
func TestSetupRunsAfterAndReturnsItsError(t *testing.T) {
	pplSqliteDB(t)
	ran := false
	if err := Setup(nil, func() error { ran = true; return nil }); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	boom := errors.New("no admin password")
	if err := Setup(nil, func() error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the seeder's", err)
	}
	if err := Setup(nil, nil); err != nil {
		t.Fatalf("nil after: %v", err)
	}
}

// Against a real Postgres (opt-in: HANDAYANI_TEST_PG_DSN): of two "pods", only
// the first runs the workers; the second takes over once the first shuts down.
func TestWorkerLockHandsOverOnRealPostgres(t *testing.T) {
	dsn := os.Getenv("HANDAYANI_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("HANDAYANI_TEST_PG_DSN not set")
	}
	db, err := openDB(withTimeZone(dsn))
	if err != nil {
		t.Fatal(err)
	}
	prev, prevRetry := DB, leaderRetry
	DB, leaderRetry = db, 100*time.Millisecond
	t.Cleanup(func() { DB, leaderRetry = prev, prevRetry })

	var first, second atomic.Bool
	ctx1, stop1 := context.WithCancel(context.Background())
	stopped1 := make(chan struct{})
	StartWorkers(ctx1, func(ctx context.Context) <-chan struct{} {
		first.Store(true)
		go func() { <-ctx.Done(); close(stopped1) }()
		return stopped1
	})
	waitFor(t, "the first pod to start its workers", first.Load)

	ctx2, stop2 := context.WithCancel(context.Background())
	defer stop2()
	StartWorkers(ctx2, func(context.Context) <-chan struct{} { second.Store(true); return make(chan struct{}) })
	time.Sleep(500 * time.Millisecond)
	if second.Load() {
		t.Fatal("the second pod started its workers while the first held the lock")
	}

	stop1()
	waitFor(t, "the second pod to take over", second.Load)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
