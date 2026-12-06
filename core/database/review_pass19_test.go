package database

import (
	"context"
	"testing"
	"time"
)

// The lock is handed on only once the workers have stopped. It used to be
// released the moment shutdown began, while the sender and dispatcher ran on
// through the request drain, so the next pod ran its own pair alongside.
func TestPass19WorkerLockWaitsForTheWorkersToStop(t *testing.T) {
	pplSqliteDB(t)
	sqlDB, err := DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	hold := func(stopped <-chan struct{}) (cancel func(), returned chan struct{}) {
		conn, err := sqlDB.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		returned = make(chan struct{})
		go func() {
			holdWorkerLock(ctx, conn, stopped)
			close(returned)
		}()
		return cancel, returned
	}

	stopped := make(chan struct{})
	cancel, returned := hold(stopped)
	cancel()
	select {
	case <-returned:
		t.Fatal("the lock was released while the workers were still running")
	case <-time.After(300 * time.Millisecond):
	}
	close(stopped)
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("the lock was not released after the workers stopped")
	}

	// A worker that never stops cannot keep the lock forever.
	prev := workerStopWait
	workerStopWait = 100 * time.Millisecond
	t.Cleanup(func() { workerStopWait = prev })
	cancel, returned = hold(make(chan struct{}))
	cancel()
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("a stuck worker kept the lock past workerStopWait")
	}
}
