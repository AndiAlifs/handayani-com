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

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

var (
	waSubMu sync.Mutex
	waSubs  = map[chan []byte]struct{}{}
)

func waSubscribe() chan []byte {
	ch := make(chan []byte, 8)
	waSubMu.Lock()
	waSubs[ch] = struct{}{}
	waSubMu.Unlock()
	return ch
}

func waUnsubscribe(ch chan []byte) {
	waSubMu.Lock()
	delete(waSubs, ch)
	waSubMu.Unlock()
}

// publishWAStatus fans a status snapshot out to every connected dashboard.
func publishWAStatus(rec models.WhatsAppSession) {
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	waSubMu.Lock()
	defer waSubMu.Unlock()
	for ch := range waSubs {
		select {
		case ch <- b:
		default: // slow reader: drop rather than stall the webhook behind it
		}
	}
}

// refreshWAStatus re-reads the session from WAHA and publishes it. Used after a
// settings change, when the cached status may describe a different host.
func refreshWAStatus() {
	client := WA()
	if client == nil {
		return
	}
	if s, err := client.GetSession(); err == nil {
		publishWAStatus(syncSession(s))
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
				ch <- b // buffered and empty at this point, so this cannot block
			}
		}
	}

	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()

	c.Stream(func(w io.Writer) bool {
		select {
		case b := <-ch:
			c.SSEvent("status", string(b))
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
