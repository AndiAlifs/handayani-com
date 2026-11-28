package handlers

// Shared helpers for the cov_msg_* tests (WhatsApp, notifications, AI).

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"handayani-core/models"
	"handayani-core/waha"

	"gorm.io/gorm"
)

// msgDB is newTestDB plus a clean queue state: no pending wake-up signal and
// an attempt clock that will not pace this test out because of an earlier one.
func msgDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := newTestDB(t)
	lastAttemptAt.Store(0)
	t.Cleanup(func() { lastAttemptAt.Store(0) })
	msgDrainSignal()
	return db
}

// msgOpenPolicy stores a send policy that holds nothing back, so a queue test
// cannot depend on the hour it runs at.
func msgOpenPolicy(t *testing.T, db *gorm.DB) models.WhatsAppSendPolicy {
	t.Helper()
	p := defaultSendPolicy()
	p.QuietHoursEnabled = false
	p.MinGapSeconds, p.JitterSeconds = 0, 0
	if err := db.Save(&p).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

// msgDrainSignal empties the worker's wake-up channel.
func msgDrainSignal() {
	for {
		select {
		case <-sendSignal:
		default:
			return
		}
	}
}

// msgKeepWAState snapshots the live WAHA config and client and puts them back
// when the test ends, for tests that reload or replace them.
func msgKeepWAState(t *testing.T) {
	t.Helper()
	waMu.RLock()
	cfg, client := waCfg, waClient
	waMu.RUnlock()
	t.Cleanup(func() {
		waMu.Lock()
		waCfg, waClient = cfg, client
		waMu.Unlock()
	})
}

// msgUseClient installs c as the live client for the rest of the test.
func msgUseClient(t *testing.T, c *waha.Client) {
	t.Helper()
	msgKeepWAState(t)
	SetWAClient(c)
}

// msgWAHAReq is one request the fake WAHA received.
type msgWAHAReq struct {
	Method string
	Path   string
	Body   map[string]any
}

// msgWAHA is a WAHA stand-in that records every request.
type msgWAHA struct {
	URL  string
	mu   sync.Mutex
	reqs []msgWAHAReq
}

func (f *msgWAHA) requests() []msgWAHAReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]msgWAHAReq(nil), f.reqs...)
}

// msgNewWAHA starts a fake WAHA answering with h. It is not installed as the
// live client; see msgInstallWAHA.
func msgNewWAHA(t *testing.T, h http.HandlerFunc) *msgWAHA {
	t.Helper()
	f := &msgWAHA{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		f.mu.Lock()
		f.reqs = append(f.reqs, msgWAHAReq{Method: r.Method, Path: r.URL.Path, Body: body})
		f.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// msgInstallWAHA starts a fake WAHA and makes it the live client (session
// "default").
func msgInstallWAHA(t *testing.T, h http.HandlerFunc) *msgWAHA {
	t.Helper()
	f := msgNewWAHA(t, h)
	msgUseClient(t, waha.New(waha.Config{BaseURL: f.URL, Session: "default"}))
	return f
}

// msgReply answers every request with v as JSON.
func msgReply(v any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(v) }
}

// msgWAHADown answers every request with a 500.
func msgWAHADown(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "waha down", http.StatusInternalServerError)
}

// msgInjected is the error the failure callbacks add.
var msgInjected = errors.New("msg: injected database failure")

// msgFailOn makes every operation of the given kind ("create", "update",
// "delete", "query") on table fail, as a broken database would. An empty table
// fails that operation everywhere.
func msgFailOn(t *testing.T, db *gorm.DB, op, table string) {
	t.Helper()
	fn := func(tx *gorm.DB) {
		if table == "" || tx.Statement.Table == table {
			_ = tx.AddError(msgInjected)
		}
	}
	name := "msg_fail_" + op + "_" + table
	var err error
	switch op {
	case "create":
		err = db.Callback().Create().Before("gorm:create").Register(name, fn)
	case "update":
		err = db.Callback().Update().Before("gorm:update").Register(name, fn)
	case "delete":
		err = db.Callback().Delete().Before("gorm:delete").Register(name, fn)
	case "query":
		err = db.Callback().Query().Before("gorm:query").Register(name, fn)
	default:
		t.Fatalf("msgFailOn: unknown operation %q", op)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// msgFailWrites makes every create, update and delete on table fail.
func msgFailWrites(t *testing.T, db *gorm.DB, table string) {
	t.Helper()
	for _, op := range []string{"create", "update", "delete"} {
		msgFailOn(t, db, op, table)
	}
}

// msgWaitFor polls cond until it holds, failing the test after a few seconds.
// For work a handler hands to a goroutine.
func msgWaitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// msgLogs returns every message-log row, oldest first.
func msgLogs(t *testing.T, db *gorm.DB) []models.WhatsAppMessageLog {
	t.Helper()
	var rows []models.WhatsAppMessageLog
	if err := db.Order("id asc").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

// msgSubscribe opens an event-stream subscription for the test.
func msgSubscribe(t *testing.T) chan waEvent {
	t.Helper()
	ch := waSubscribe()
	t.Cleanup(func() { waUnsubscribe(ch) })
	return ch
}

// msgNextEvent waits for the next frame named name, skipping others.
func msgNextEvent(t *testing.T, ch chan waEvent, name string) map[string]any {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.Name != name {
				continue
			}
			var out map[string]any
			if err := json.Unmarshal(ev.Data, &out); err != nil {
				t.Fatalf("event %q is not JSON: %s", name, ev.Data)
			}
			return out
		case <-timeout:
			t.Fatalf("no %q event arrived", name)
		}
	}
}

// msgNoEvent asserts nothing is waiting on ch.
func msgNoEvent(t *testing.T, ch chan waEvent) {
	t.Helper()
	select {
	case ev := <-ch:
		t.Fatalf("unexpected %q event: %s", ev.Name, ev.Data)
	default:
	}
}

// msgStr and msgUint make pointers for model fields.
func msgStr(s string) *string { return &s }
func msgUint(u uint) *uint    { return &u }
