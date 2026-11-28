package handlers

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"handayani-core/models"
	"handayani-core/waha"

	"github.com/gin-gonic/gin"
)

func msgSubscriberCount() int {
	waSubMu.Lock()
	defer waSubMu.Unlock()
	return len(waSubs)
}

func TestMsgPublishFansOutAndDropsForSlowReaders(t *testing.T) {
	ch := msgSubscribe(t)
	other := msgSubscribe(t)

	publishWAStatus(models.WhatsAppSession{SessionName: "default", Status: "WORKING"})
	if ev := msgNextEvent(t, ch, "status"); ev["status"] != "WORKING" {
		t.Fatalf("first subscriber got %v", ev)
	}
	if ev := msgNextEvent(t, other, "status"); ev["status"] != "WORKING" {
		t.Fatalf("second subscriber got %v", ev)
	}

	// A reader that never drains its buffer is skipped, not waited on: the
	// publisher returns even though the channel is full.
	for i := 0; i < cap(ch)+3; i++ {
		publishWAMessage(models.WhatsAppMessageLog{ID: uint(i + 1)})
	}
	if len(ch) != cap(ch) {
		t.Fatalf("buffer holds %d, want it full at %d", len(ch), cap(ch))
	}
}

func TestMsgPublishSkipsUnencodablePayload(t *testing.T) {
	ch := msgSubscribe(t)
	publishWAEvent("status", make(chan int))
	msgNoEvent(t, ch)
}

func TestMsgUnsubscribedChannelReceivesNothing(t *testing.T) {
	before := msgSubscriberCount()
	ch := waSubscribe()
	if msgSubscriberCount() != before+1 {
		t.Fatal("subscribe did not register the channel")
	}
	waUnsubscribe(ch)
	if msgSubscriberCount() != before {
		t.Fatal("unsubscribe left the channel registered")
	}
	publishWAStatus(models.WhatsAppSession{Status: "WORKING"})
	msgNoEvent(t, ch)
}

func TestMsgRefreshWAStatus(t *testing.T) {
	db := msgDB(t)
	events := msgSubscribe(t)

	// No client configured: nothing to ask, nothing pushed.
	msgUseClient(t, nil)
	refreshWAStatus()
	msgNoEvent(t, events)

	// WAHA down: nothing cached, nothing pushed.
	msgInstallWAHA(t, msgWAHADown)
	refreshWAStatus()
	msgNoEvent(t, events)
	var n int64
	db.Model(&models.WhatsAppSession{}).Count(&n)
	if n != 0 {
		t.Fatal("a failed refresh wrote the cache")
	}

	// WAHA up: cached and pushed exactly once.
	msgInstallWAHA(t, msgReply(map[string]any{"name": "default", "status": "WORKING"}))
	refreshWAStatus()
	if ev := msgNextEvent(t, events, "status"); ev["status"] != "WORKING" {
		t.Fatalf("pushed = %v", ev)
	}
	msgNoEvent(t, events)
	var rec models.WhatsAppSession
	if err := db.Where("session_name = ?", "default").First(&rec).Error; err != nil || rec.Status != "WORKING" {
		t.Fatalf("cached = %+v (%v)", rec, err)
	}
}

// msgStream is an open text/event-stream response.
type msgStream struct {
	resp  *http.Response
	lines chan string
}

// msgOpenStream serves WhatsAppEvents on a real server and connects to it,
// returning once the handler is subscribed. Everything is torn down at the
// end of the test, the handler's exit included.
func msgOpenStream(t *testing.T, ping time.Duration) *msgStream {
	t.Helper()
	prevPing := waPingInterval
	waPingInterval = ping // before the server exists, so its goroutines see it
	t.Cleanup(func() { waPingInterval = prevPing })

	r := gin.New()
	r.GET("/events", WhatsAppEvents)
	srv := httptest.NewServer(r)
	ctx, cancel := context.WithCancel(context.Background())

	before := msgSubscriberCount()
	type result struct {
		resp *http.Response
		err  error
	}
	done := make(chan result, 1)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/events", nil)
		resp, err := srv.Client().Do(req)
		done <- result{resp, err}
	}()
	t.Cleanup(func() {
		cancel()
		srv.Close() // blocks until the handler has returned
		if n := msgSubscriberCount(); n != before {
			t.Errorf("subscribers = %d after the stream closed, want %d", n, before)
		}
	})
	msgWaitFor(t, "the stream to subscribe", func() bool { return msgSubscriberCount() > before })

	// Headers arrive with the first frame, so the caller must make one happen
	// (or have one seeded) before reading; Do is still pending here.
	s := &msgStream{lines: make(chan string, 64)}
	go func() {
		res := <-done
		if res.err != nil {
			close(s.lines)
			return
		}
		s.resp = res.resp
		sc := bufio.NewScanner(res.resp.Body)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
		close(s.lines)
	}()
	return s
}

// next returns the next line starting with prefix, skipping others.
func (s *msgStream) next(t *testing.T, prefix string) string {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case line, ok := <-s.lines:
			if !ok {
				t.Fatalf("stream ended before a %q line", prefix)
			}
			if strings.HasPrefix(line, prefix) {
				return line
			}
		case <-timeout:
			t.Fatalf("no %q line arrived", prefix)
		}
	}
}

// A fresh subscriber is seeded with the cached status, then receives every
// frame published while it is connected.
func TestMsgWhatsAppEventsSeedsThenStreams(t *testing.T) {
	db := msgDB(t)
	msgUseClient(t, waha.New(waha.Config{BaseURL: "http://unused.test", Session: "default"}))
	db.Create(&models.WhatsAppSession{SessionName: "default", Status: "WORKING", PhoneNumber: "628111"})

	s := msgOpenStream(t, time.Hour)
	if got := s.next(t, "event:"); got != "event:status" {
		t.Fatalf("first frame = %q", got)
	}
	if data := s.next(t, "data:"); !strings.Contains(data, `"status":"WORKING"`) || !strings.Contains(data, `"phoneNumber":"628111"`) {
		t.Fatalf("seed data = %q", data)
	}
	// gin's SSE renderer appends ";charset=utf-8" to the type.
	for k, v := range map[string]string{"Content-Type": "text/event-stream", "Cache-Control": "no-cache", "X-Accel-Buffering": "no"} {
		if got := s.resp.Header.Get(k); !strings.HasPrefix(got, v) {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}

	publishWAMessage(models.WhatsAppMessageLog{ID: 7, Direction: "inbound", Content: "halo"})
	if got := s.next(t, "event:"); got != "event:message" {
		t.Fatalf("second frame = %q", got)
	}
	if data := s.next(t, "data:"); !strings.Contains(data, `"content":"halo"`) || !strings.Contains(data, `"id":7`) {
		t.Fatalf("message data = %q", data)
	}
}

// With no client (or no cached row) nothing is seeded; the first frame is the
// first thing published.
func TestMsgWhatsAppEventsWithoutClientSeedsNothing(t *testing.T) {
	db := msgDB(t)
	msgUseClient(t, nil)
	db.Create(&models.WhatsAppSession{SessionName: "default", Status: "WORKING"})

	s := msgOpenStream(t, time.Hour)
	publishWAStatus(models.WhatsAppSession{SessionName: "default", Status: "FAILED"})
	s.next(t, "event:status")
	if data := s.next(t, "data:"); !strings.Contains(data, `"status":"FAILED"`) {
		t.Fatalf("first data = %q, want the published frame, not a seed", data)
	}
}

// An idle stream sends comment frames so proxies keep the connection open.
func TestMsgWhatsAppEventsPingsWhenIdle(t *testing.T) {
	msgDB(t)
	msgUseClient(t, waha.New(waha.Config{BaseURL: "http://unused.test", Session: "default"})) // no cached row

	s := msgOpenStream(t, 5*time.Millisecond)
	if got := s.next(t, ":"); got != ": ping" {
		t.Fatalf("idle frame = %q", got)
	}
}
