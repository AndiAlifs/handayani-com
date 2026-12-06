package handlers

// Server-sent events for the WhatsApp screen. The dashboard subscribes once and
// the gateway pushes session status as it changes, instead of the page polling
// or the user pressing Refresh.
//
// Deliberately in-process and best-effort: a dropped event costs a stale badge
// until the next one arrives, and the screen keeps its manual Refresh as a
// backstop. A publisher must never block on a slow browser, so each subscriber
// gets a buffered channel and is skipped when that buffer is full.

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"handayani-core/auth"
	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/observability"

	"github.com/gin-gonic/gin"
)

var (
	waSubMu sync.Mutex
	waSubs  = map[chan waEvent]struct{}{}
)

func waSubscribe() chan waEvent {
	ch := make(chan waEvent, 8)
	waSubMu.Lock()
	waSubs[ch] = struct{}{}
	waSubMu.Unlock()
	return ch
}

func waUnsubscribe(ch chan waEvent) {
	waSubMu.Lock()
	delete(waSubs, ch)
	waSubMu.Unlock()
}

// waPingInterval spaces the keep-alive comment frames. A variable only so a test
// can see a ping without waiting 25 seconds for one.
var waPingInterval = 25 * time.Second

// waEvent is one frame on the stream. The name becomes the SSE event type, so
// the browser can tell a status change from a message row.
type waEvent struct {
	Name string
	Data []byte
}

// publishWAEvent fans one frame out to every connected dashboard.
func publishWAEvent(name string, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ev := waEvent{Name: name, Data: b}
	waSubMu.Lock()
	defer waSubMu.Unlock()
	for ch := range waSubs {
		select {
		case ch <- ev:
		default: // slow reader: drop rather than stall the webhook behind it
		}
	}
}

// publishWAStatus pushes a session-status snapshot and updates the Prometheus gauge.
func publishWAStatus(rec models.WhatsAppSession) {
	if rec.Status != "" {
		observability.SetWAHAStatus(rec.Status)
	}
	publishWAEvent("status", rec)
}

// publishWAMessage pushes a message-log row — a new message, or an existing one
// whose delivery status changed. The browser upserts by id, so both are the
// same frame.
func publishWAMessage(rec models.WhatsAppMessageLog) { publishWAEvent("message", rec) }

// refreshWAStatus re-reads the session from WAHA and publishes it. Used after a
// settings change, when the cached status may describe a different host.
func refreshWAStatus() {
	client := WA()
	if client == nil {
		return
	}
	if s, err := client.GetSession(); err == nil {
		syncSession(s) // publishes; wrapping it in publishWAStatus sent every frame twice
	}
}

// WhatsAppEvents streams session status as text/event-stream.
//
// Note the browser cannot use EventSource here: it has no way to send the
// Authorization header this route requires, and putting a JWT in the query
// string would write it into every access log. The Angular client reads the
// stream with fetch() instead.
func WhatsAppEvents(c *gin.Context) {
	ch := waSubscribe()
	defer waUnsubscribe(ch)

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no") // keep proxies from buffering

	// Seed the stream with current state so a fresh subscriber renders straight
	// away rather than waiting for something to change.
	var rec models.WhatsAppSession
	if client := WA(); client != nil {
		if database.DB.Where("session_name = ?", client.Session).First(&rec).Error == nil {
			if b, err := json.Marshal(rec); err == nil {
				// Buffered and empty at this point, so this cannot block.
				ch <- waEvent{Name: "status", Data: b}
			}
		}
	}

	ping := time.NewTicker(waPingInterval)
	defer ping.Stop()

	// The stream ends when the token that opened it expires. Every other
	// request is checked against the token as it arrives; this one used to
	// run for as long as the tab stayed open, so a manager signed out by
	// expiry (or removed, which takes effect at expiry) went on receiving
	// every student's and lead's messages, numbers and all. The screen does
	// not reconnect on its own: it shows the stream as not live, and its next
	// request with the expired token signs it out.
	var expired <-chan time.Time
	if exp, ok := c.Get(auth.TokenExpiresAtKey); ok {
		if at, ok := exp.(time.Time); ok {
			timer := time.NewTimer(time.Until(at))
			defer timer.Stop()
			expired = timer.C
		}
	}

	c.Stream(func(w io.Writer) bool {
		select {
		case <-expired:
			return false
		case ev := <-ch:
			c.SSEvent(ev.Name, string(ev.Data))
			return true
		case <-ping.C:
			// A comment frame keeps idle proxies from closing the connection.
			fmt.Fprint(w, ": ping\n\n")
			return true
		case <-c.Request.Context().Done():
			return false
		}
	})
}
