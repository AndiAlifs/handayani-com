package handlers

import (
	"context"
	"testing"
	"time"
)

// The sender and the dispatcher stop when their context ends, so the worker
// lock can be handed on without two pods running them at once.
func TestPass19BackgroundWorkersStopWithTheirContext(t *testing.T) {
	newTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := StartBackgroundWorkers(ctx)
	select {
	case <-stopped:
		t.Fatal("the workers stopped before they were told to")
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("the workers kept running after their context ended")
	}
}
