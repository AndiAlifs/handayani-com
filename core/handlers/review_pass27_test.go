package handlers

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"handayani-core/auth"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
)

// The WhatsApp event stream ends when the token that opened it expires. It
// used to run for as long as the connection stayed open, carrying every
// message's text and number to a session whose token was long expired.
func TestPass27WhatsAppEventsEndWhenTheTokenExpires(t *testing.T) {
	msgDB(t)
	msgUseClient(t, nil)
	prevPing := waPingInterval
	waPingInterval = time.Hour // nothing but the expiry may end it
	t.Cleanup(func() { waPingInterval = prevPing })

	r := gin.New()
	r.GET("/events", func(c *gin.Context) {
		c.Set(auth.TokenExpiresAtKey, time.Now().Add(300*time.Millisecond))
		c.Next()
	}, WhatsAppEvents)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	before := msgSubscriberCount()
	ended := make(chan []string, 1)
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/events", nil)
		resp, err := srv.Client().Do(req)
		if err != nil {
			ended <- nil
			return
		}
		defer resp.Body.Close()
		var lines []string
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines = append(lines, sc.Text())
		}
		ended <- lines
	}()
	msgWaitFor(t, "the stream to subscribe", func() bool { return msgSubscriberCount() > before })
	// A frame while the token is still good is delivered.
	publishWAMessage(models.WhatsAppMessageLog{ID: 1, Direction: "inbound", Content: "sebelum"})

	select {
	case lines := <-ended:
		if lines == nil {
			t.Fatal("the request failed")
		}
		got := false
		for _, l := range lines {
			if l == "event:message" {
				got = true
			}
		}
		if !got {
			t.Errorf("the frame sent before expiry never arrived: %q", lines)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("the stream outlived its token")
	}
	msgWaitFor(t, "the stream to unsubscribe", func() bool { return msgSubscriberCount() == before })
	// Published after expiry: nobody is listening, and nothing blocks.
	publishWAMessage(models.WhatsAppMessageLog{ID: 2, Direction: "inbound", Content: "sesudah"})
}
