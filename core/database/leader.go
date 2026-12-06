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
	// workerStopWait caps how long shutdown waits for the workers to stop
	// before handing the lock on anyway: a send stuck on a dead WAHA must not
	// keep every other pod from ever taking over.
	workerStopWait = 15 * time.Second
	leaderLost  = func(err error) {
		log.Fatalf("Workers: lost the worker lock (%v); exiting so a fresh pod can take over", err)
	}
)

// StartWorkers calls start once this process holds the worker lock, and keeps
// holding it until ctx is cancelled. start's workers must stop when its ctx
// ends and close the channel it returns once they have; only then is the lock
// released for the next pod, so two pods never run them at once. It returns
// immediately; the waiting happens in the background.
//
// If the lock's connection fails while held, the process exits: another pod
// may already be taking the lock, so carrying on would run the workers twice.
//
// Off Postgres (the sqlite tests) there is nothing to coordinate and start
// runs at once.
func StartWorkers(ctx context.Context, start func(ctx context.Context) <-chan struct{}) {
	if !isPostgres(DB) {
		start(ctx)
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
		stopped := start(ctx)
		holdWorkerLock(ctx, conn, stopped)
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
// waits for the workers to stop and releases the lock. A failed check means
// the lock may already be gone.
//
// The lock used to be released the moment ctx ended, while the workers ran
// on through the request drain, and the next pod took it over meanwhile.
func holdWorkerLock(ctx context.Context, conn *sql.Conn, stopped <-chan struct{}) {
	tick := time.NewTicker(leaderCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			select {
			case <-stopped:
			case <-time.After(workerStopWait):
				log.Printf("Workers: still running after %s; releasing the worker lock anyway", workerStopWait)
			}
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
