package database

// The worker lock: which gateway pod runs the background workers.
//
// The WhatsApp queue drainer and the notification dispatcher must each run in
// exactly one process. Two drainers would each keep the per-send spacing and
// still double the send rate (the pattern that gets an unofficial WhatsApp
// account banned), and two dispatchers would send every reminder twice. A
// Kubernetes rolling update briefly runs two pods even at replicas: 1, so
// "only deploy one" is not enough.
//
// The pod that holds a session-level advisory lock is the one that runs them.
// The others poll until it is released — when the holder shuts down cleanly,
// or when its connection dies and Postgres drops the lock with it.

import (
	"context"
	"database/sql"
	"log"
	"time"
)

// workerLockKey is the advisory lock key the worker holder takes. Distinct
// from migrationLockKey, so migrating never waits on a running pod.
const workerLockKey = 7_311_043

// Variables so a test can shorten the waits and observe a lost lock without
// the process exiting.
var (
	leaderRetry = 10 * time.Second
	leaderCheck = 10 * time.Second
	leaderLost  = func(err error) {
		log.Fatalf("Workers: lost the worker lock (%v); exiting so a fresh pod can take over", err)
	}
)

// StartWorkers calls start once this process holds the worker lock, and keeps
// holding it until ctx is cancelled, when the lock is released for the next
// pod. It returns immediately; the waiting happens in the background.
//
// If the lock's connection fails while held, the process exits: start's
// workers cannot be stopped, and another pod may already be taking the lock,
// so carrying on would run them twice.
//
// Off Postgres (the sqlite tests) there is nothing to coordinate and start
// runs at once.
func StartWorkers(ctx context.Context, start func()) {
	if !isPostgres(DB) {
		start()
		return
	}
	sqlDB, err := DB.DB()
	if err != nil {
		leaderLost(err)
		return
	}
	go func() {
		conn := acquireWorkerLock(ctx, sqlDB)
		if conn == nil {
			return // ctx was cancelled while waiting
		}
		log.Println("Workers: this pod holds the worker lock; starting the WhatsApp sender and notification dispatcher")
		start()
		holdWorkerLock(ctx, conn)
	}()
}

// acquireWorkerLock polls until the lock is this process's, and returns the
// connection that holds it; nil when ctx ends first.
func acquireWorkerLock(ctx context.Context, sqlDB *sql.DB) *sql.Conn {
	waiting := false
	for {
		if conn, err := sqlDB.Conn(ctx); err == nil {
			var got bool
			err = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", workerLockKey).Scan(&got)
			if err == nil && got {
				return conn
			}
			_ = conn.Close()
			if err != nil {
				log.Printf("Workers: trying the worker lock: %v", err)
			} else if !waiting {
				log.Println("Workers: another pod holds the worker lock; waiting to take over")
				waiting = true
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(leaderRetry):
		}
	}
}

// holdWorkerLock keeps the lock's connection alive until ctx ends, then
// releases the lock. A failed check means the lock may already be gone.
func holdWorkerLock(ctx context.Context, conn *sql.Conn) {
	tick := time.NewTicker(leaderCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			release, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := conn.ExecContext(release, "SELECT pg_advisory_unlock($1)", workerLockKey); err != nil {
				log.Printf("Workers: releasing the worker lock: %v", err)
			}
			_ = conn.Close()
			log.Println("Workers: released the worker lock")
			return
		case <-tick.C:
			if err := conn.PingContext(ctx); err != nil && ctx.Err() == nil {
				_ = conn.Close()
				leaderLost(err)
				return
			}
		}
	}
}
