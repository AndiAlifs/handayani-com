package handlers

// Opt-in: the instructor lock only engages on Postgres, so the sqlite suite
// cannot see whether it works. Run against a dev database with
//
//	HANDAYANI_TEST_PG_DSN='host=127.0.0.1 user=handayani password=password dbname=handayani sslmode=disable' \
//	  go test ./handlers -run InstructorLock
//
// It only takes row locks on two existing users; it writes nothing.

import (
	"os"
	"sync"
	"testing"
	"time"

	"handayani-core/database"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestInstructorLockSerialisesOnPostgres(t *testing.T) {
	dsn := os.Getenv("HANDAYANI_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("set HANDAYANI_TEST_PG_DSN to run against Postgres")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	prev := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = prev })

	var ids []uint
	if err := db.Raw("SELECT id FROM users ORDER BY id LIMIT 2").Scan(&ids).Error; err != nil || len(ids) < 2 {
		t.Skipf("needs two users in the database (got %v, %v)", ids, err)
	}

	// Two holders of one instructor's lock never overlap.
	type span struct{ start, end time.Time }
	var (
		mu    sync.Mutex
		spans []span
		wg    sync.WaitGroup
	)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := withInstructorLock(ids[0], func(tx *gorm.DB) error {
				start := time.Now()
				time.Sleep(300 * time.Millisecond)
				mu.Lock()
				spans = append(spans, span{start, time.Now()})
				mu.Unlock()
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(spans) != 2 {
		t.Fatalf("want 2 lock holders, got %d", len(spans))
	}
	if a, b := spans[0], spans[1]; a.start.Before(b.end) && b.start.Before(a.end) {
		t.Errorf("two holders of instructor %d's lock overlapped: %v and %v", ids[0], a, b)
	}

	// Two moves locking the same pair in opposite orders both finish: the
	// locks are taken in id order, so neither can wait on the other.
	done := make(chan error, 2)
	for _, order := range [][]uint{{ids[0], ids[1]}, {ids[1], ids[0]}} {
		order := order
		go func() {
			done <- withInstructorLocks(order, func(tx *gorm.DB) error {
				time.Sleep(200 * time.Millisecond)
				return nil
			})
		}()
	}
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("lock pair: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("locking the same two instructors in opposite orders deadlocked")
		}
	}
}
